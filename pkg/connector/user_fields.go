package connector

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/conductorone/baton-coupa/pkg/connector/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

// Inner keys of the map fields.
const (
	referenceKeyID       = "id"
	referenceKeyName     = "name"
	referenceKeyAmount   = "amount"
	referenceKeyCurrency = "currency"
	referenceKeyCode     = "code"
)

// maxExactInteger is the largest integer up to which a float64, the only number
// a structpb.Value can hold, represents every integer.
const maxExactInteger = 1 << 53

// userFields reads user attributes from an account profile or from action
// arguments. A missing or null value is unset. A value of the wrong type or
// shape is an InvalidArgument error that names the field.
type userFields map[string]*structpb.Value

func invalidField(key, reason string) error {
	return status.Errorf(codes.InvalidArgument, "baton-coupa: %s %s", key, reason)
}

func (f userFields) lookup(key string) (*structpb.Value, bool) {
	value := f[key]
	switch value.GetKind().(type) {
	case nil, *structpb.Value_NullValue:
		return nil, false
	default:
		return value, true
	}
}

// text returns the trimmed text; a blank text is the same as unset.
func (f userFields) text(key string) (string, error) {
	value, ok := f.lookup(key)
	if !ok {
		return "", nil
	}
	kind, ok := value.GetKind().(*structpb.Value_StringValue)
	if !ok {
		return "", invalidField(key, "must be text")
	}
	return strings.TrimSpace(kind.StringValue), nil
}

func (f userFields) boolean(key string) (*bool, error) {
	value, ok := f.lookup(key)
	if !ok {
		return nil, nil
	}
	kind, ok := value.GetKind().(*structpb.Value_BoolValue)
	if !ok {
		return nil, invalidField(key, "must be a boolean")
	}
	result := kind.BoolValue
	return &result, nil
}

func (f userFields) object(key string) (*structpb.Struct, error) {
	value, ok := f.lookup(key)
	if !ok {
		return nil, nil
	}
	kind, ok := value.GetKind().(*structpb.Value_StructValue)
	if !ok {
		return nil, invalidField(key, "must be a map")
	}
	return kind.StructValue, nil
}

// address reads {"id": 7} or {"name": "HQ"}.
func (f userFields) address(key string) (*client.ObjectReference, error) {
	object, err := f.object(key)
	if err != nil || object == nil {
		return nil, err
	}

	fields := object.GetFields()
	id, hasID := fields[referenceKeyID]
	name, hasName := fields[referenceKeyName]
	if len(fields) != 1 || (!hasID && !hasName) {
		return nil, invalidField(key, `must have exactly one key, "id" or "name"`)
	}

	if hasID {
		value, ok := positiveInteger(id)
		if !ok {
			return nil, invalidField(key, `"id" must be a positive integer`)
		}
		return &client.ObjectReference{ID: value}, nil
	}

	value := strings.TrimSpace(name.GetStringValue())
	if value == "" {
		return nil, invalidField(key, `"name" must be non-empty text`)
	}
	return &client.ObjectReference{Name: value}, nil
}

// approvalLimit reads {"name": "Director"} or
// {"amount": 25000, "currency": {"code": "USD"}}.
func (f userFields) approvalLimit(key string) (*client.ApprovalLimitReference, error) {
	object, err := f.object(key)
	if err != nil || object == nil {
		return nil, err
	}

	fields := object.GetFields()
	for inner := range fields {
		if !slices.Contains([]string{referenceKeyName, referenceKeyAmount, referenceKeyCurrency}, inner) {
			return nil, invalidField(key, `accepts only the keys "name", or "amount" and "currency"`)
		}
	}

	name, hasName := fields[referenceKeyName]
	amount, hasAmount := fields[referenceKeyAmount]
	currency, hasCurrency := fields[referenceKeyCurrency]
	switch {
	case hasName && (hasAmount || hasCurrency):
		return nil, invalidField(key, `must have either "name", or "amount" and "currency", not both`)
	case hasName:
		value := strings.TrimSpace(name.GetStringValue())
		if value == "" {
			return nil, invalidField(key, `"name" must be non-empty text`)
		}
		return &client.ApprovalLimitReference{Name: value}, nil
	case !hasAmount || !hasCurrency:
		// Coupa answers 200 and ignores an amount without a currency.
		return nil, invalidField(key, `must have "name", or both "amount" and "currency"`)
	}

	number, ok := amount.GetKind().(*structpb.Value_NumberValue)
	if !ok || math.IsNaN(number.NumberValue) || math.IsInf(number.NumberValue, 0) || number.NumberValue < 0 {
		return nil, invalidField(key, `"amount" must be a number that is not negative`)
	}

	currencyFields := currency.GetStructValue().GetFields()
	code := strings.TrimSpace(currencyFields[referenceKeyCode].GetStringValue())
	if code == "" || len(currencyFields) != 1 {
		return nil, invalidField(key, `"currency" must be a map with only "code", such as {"code": "USD"}`)
	}

	return &client.ApprovalLimitReference{
		// The shortest decimal that identifies the number, without an exponent.
		// math.Abs only turns a negative zero into zero.
		Amount:   json.Number(strconv.FormatFloat(math.Abs(number.NumberValue), 'f', -1, 64)),
		Currency: &client.CurrencyReference{Code: code},
	}, nil
}

// references reads a list of IDs and, if allowNames is set, names. The schema
// declares a list of text, so a text made only of digits is an ID.
func (f userFields) references(key string, allowNames bool) ([]client.ObjectReference, error) {
	value, ok := f.lookup(key)
	if !ok {
		return nil, nil
	}
	list, ok := value.GetKind().(*structpb.Value_ListValue)
	if !ok {
		return nil, invalidField(key, "must be a list")
	}

	reason := "must contain only positive integer IDs"
	if allowNames {
		reason = "must contain only positive integer IDs or non-empty names"
	}

	var references []client.ObjectReference
	for _, item := range list.ListValue.GetValues() {
		if id, ok := positiveInteger(item); ok {
			references = append(references, client.ObjectReference{ID: id})
			continue
		}

		text := strings.TrimSpace(item.GetStringValue())
		if text == "" {
			return nil, invalidField(key, reason)
		}
		if isDigits(text) {
			id, ok := positiveIntegerText(text)
			if !ok {
				return nil, invalidField(key, reason)
			}
			references = append(references, client.ObjectReference{ID: id})
			continue
		}
		if !allowNames {
			return nil, invalidField(key, reason)
		}
		references = append(references, client.ObjectReference{Name: text})
	}
	return references, nil
}

func positiveInteger(value *structpb.Value) (int, bool) {
	kind, ok := value.GetKind().(*structpb.Value_NumberValue)
	if !ok {
		return 0, false
	}
	number := kind.NumberValue
	if number != math.Trunc(number) || number < 1 || number > maxExactInteger {
		return 0, false
	}
	return int(number), true
}

func positiveIntegerText(text string) (int, bool) {
	if !isDigits(text) {
		return 0, false
	}
	number, err := strconv.Atoi(text)
	return number, err == nil && number > 0
}

func isDigits(text string) bool {
	return strings.Trim(text, "0123456789") == ""
}

// unknownKeys returns, sorted, the keys that are not in the known set.
func unknownKeys[V any](fields map[string]*structpb.Value, known map[string]V) []string {
	var unknown []string
	for key := range fields {
		if _, ok := known[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	slices.Sort(unknown)
	return unknown
}

// responseFlag reads a boolean of a user response. It returns nil when the
// response does not carry it.
func responseFlag(raw json.RawMessage) *bool {
	var flag *bool
	if len(raw) == 0 || json.Unmarshal(raw, &flag) != nil {
		return nil
	}
	return flag
}

// missingCustomFields returns, sorted, the requested custom field names that are
// not in the custom-fields object of a user response. Coupa lists every existing
// field there, blank ones included, and ignores the other names with a 200. It
// takes underscores for hyphens, but names are case-sensitive. The second result
// is false when the response has no such object.
func missingCustomFields(requested map[string]any, raw json.RawMessage) ([]string, bool) {
	var fields map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, false
	}
	hyphenated := func(name string) string { return strings.ReplaceAll(name, "_", "-") }

	existing := make(map[string]struct{}, len(fields))
	for name := range fields {
		existing[hyphenated(name)] = struct{}{}
	}
	var missing []string
	for name := range requested {
		if _, ok := existing[hyphenated(name)]; !ok {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	return missing, true
}

// limitCheck pairs a requested approval limit with the one Coupa returned.
type limitCheck struct {
	key       string
	requested *client.ApprovalLimitReference
	response  json.RawMessage
}

// checkLimits returns the keys of the requested limits that Coupa did not apply
// and of those that the response does not let us confirm.
func checkLimits(checks []limitCheck) ([]string, []string) {
	var notApplied, unconfirmed []string
	for _, check := range checks {
		if check.requested == nil {
			continue
		}
		switch check.requested.Outcome(check.response) {
		case client.ApprovalLimitApplied:
		case client.ApprovalLimitNotApplied:
			notApplied = append(notApplied, check.key)
		case client.ApprovalLimitUnconfirmed:
			unconfirmed = append(unconfirmed, check.key)
		}
	}
	return notApplied, unconfirmed
}

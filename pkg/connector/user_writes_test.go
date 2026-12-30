package connector

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	config "github.com/conductorone/baton-sdk/pb/c1/config/v1"
	v2 "github.com/conductorone/baton-sdk/pb/c1/connector/v2"
	"github.com/conductorone/baton-sdk/pkg/actions"
	"github.com/grpc-ecosystem/go-grpc-middleware/logging/zap/ctxzap"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const directorLimit = `{"id":2,"name":"Director","amount":"5000.00","currency":{"code":"USD"}}`

// fakeCoupa answers every write with one response and records the requests,
// including the token requests.
type fakeCoupa struct {
	mu       sync.Mutex
	requests []string
	writes   []string
}

func (f *fakeCoupa) recorded() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, f.writes
}

func newFakeCoupa(t *testing.T, statusCode int, response string) (*Connector, *fakeCoupa) {
	t.Helper()

	fake := &fakeCoupa{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		isToken := r.URL.Path == "/oauth2/token"

		fake.mu.Lock()
		fake.requests = append(fake.requests, r.Method+" "+r.URL.RequestURI())
		if !isToken {
			fake.writes = append(fake.writes, r.Method+" "+r.URL.RequestURI()+" "+strings.TrimSpace(string(body)))
		}
		fake.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if isToken {
			_, _ = io.WriteString(w, `{"access_token":"test","token_type":"bearer","expires_in":3600}`)
			return
		}
		w.WriteHeader(statusCode)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)

	c, err := New(context.Background(), "", "id", "secret", false, false, server.URL)
	require.NoError(t, err)
	return c, fake
}

// loggingContext returns a context whose logger writes warnings to the buffer.
func loggingContext() (context.Context, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	core := zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(logs), zapcore.WarnLevel)
	return ctxzap.ToContext(context.Background(), zap.New(core)), logs
}

func amountLimit(amount any, currency string) map[string]any {
	return map[string]any{"amount": amount, "currency": map[string]any{"code": currency}}
}

func createAccount(ctx context.Context, t *testing.T, c *Connector, fields map[string]any) error {
	t.Helper()

	builder := newUserBuilder(ctx, c.client, false, false)
	response, _, _, err := builder.CreateAccount(ctx, &v2.AccountInfo{
		Login:   "john",
		Emails:  []*v2.AccountInfo_Email{{Address: "john@example.com", IsPrimary: true}},
		Profile: profile(t, fields),
	}, nil)
	if err != nil {
		require.Nil(t, response)
		return err
	}
	require.IsType(t, &v2.CreateAccountResponse_SuccessResult{}, response)
	return nil
}

func TestCreateAccountBody(t *testing.T) {
	const base = `POST /api/users {"login":"john","email":"john@example.com",`

	tests := []struct {
		name     string
		fields   map[string]any
		expected string
	}{
		{"no optional fields", nil, base + `"active":true}`},
		{
			"existing fields are unchanged",
			map[string]any{
				"firstname": " John ", "lastname": "Doe", "sso-identifier": " sso ", "employee-number": "E1", "manager.login": "jane",
				"purchasing-user": false, "invoicing-user": true, "sourcing-user": false, "account-security-type": 2,
				"authentication-method": "saml", "default-locale": "en", "default-account-type": "Corporate", "default-currency": "USD",
				"custom-fields": map[string]any{"cost-center": "", "desk": 42},
			},
			base + `"firstname":" John ","lastname":"Doe","active":true,"sso-identifier":"sso","employee-number":"E1","manager":{"login":"jane"},` +
				`"purchasing-user":false,"invoicing-user":true,"sourcing-user":false,"account-security-type":2,"authentication-method":"saml",` +
				`"default-locale":"en","default-account-type":{"name":"Corporate"},"default-currency":{"code":"USD"},` +
				`"custom-fields":{"cost-center":"","desk":42}}`,
		},
		{
			"existing fields still ignore a wrong type",
			map[string]any{"purchasing-user": "false", "account-security-type": "2", "manager.login": 7, "custom-fields": "x", "default-currency": true},
			base + `"active":true}`,
		},
		{
			"new fields",
			map[string]any{
				"expense-user": true, "department": " Finance ", "employee-payment-channel": "ERP", "default-address": map[string]any{"id": 7},
				"expense-self-approval-limit": amountLimit(100, "USD"), "expense-approval-limit": map[string]any{"name": "Senior Manager"},
				"invoice-approval-limit": amountLimit(34000.55, "USD"), "requisition-approval-limit": amountLimit(123456789012.34, "USD"),
				"roles": []any{"10", 10009}, "content-groups": []any{"1", 2, "Everyone"},
			},
			base + `"active":true,"expense-user":true,"department":{"name":"Finance"},"employee-payment-channel":"ERP","default-address":{"id":7},` +
				`"expense-self-approval-limit":{"amount":100,"currency":{"code":"USD"}},"expense-approval-limit":{"name":"Senior Manager"},` +
				`"invoice-approval-limit":{"amount":34000.55,"currency":{"code":"USD"}},"requisition-approval-limit":{"amount":123456789012.34,"currency":{"code":"USD"}},` +
				`"roles":[{"id":10},{"id":10009}],"content-groups":[{"id":1},{"id":2},{"name":"Everyone"}]}`,
		},
		{"false", map[string]any{"expense-user": false}, base + `"active":true,"expense-user":false}`},
		{
			"zero amount",
			map[string]any{"invoice-approval-limit": amountLimit(0, "USD")},
			base + `"active":true,"invoice-approval-limit":{"amount":0,"currency":{"code":"USD"}}}`,
		},
		{"address by name", map[string]any{"default-address": map[string]any{"name": "HQ"}}, base + `"active":true,"default-address":{"name":"HQ"}}`},
		{
			"blank, null and empty new fields are omitted",
			map[string]any{"department": "  ", "employee-payment-channel": "", "expense-user": nil, "roles": []any{}, "invoice-approval-limit": nil},
			base + `"active":true}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, fake := newFakeCoupa(t, http.StatusCreated, `{"id":5,"login":"john","email":"john@example.com","fullname":"John Doe","active":true}`)
			require.NoError(t, createAccount(context.Background(), t, c, test.fields))

			_, writes := fake.recorded()
			require.Equal(t, []string{test.expected}, writes)
		})
	}
}

// wrongShapes are values that no map or limit field accepts, by field kind.
var (
	wrongLimits = map[string]any{
		"text":              "Director",
		"number":            5000,
		"empty":             map[string]any{},
		"both forms":        map[string]any{"name": "Director", "amount": 1, "currency": map[string]any{"code": "USD"}},
		"name and currency": map[string]any{"name": "Director", "currency": map[string]any{"code": "USD"}},
		"blank name":        map[string]any{"name": " "},
		"numeric name":      map[string]any{"name": 5},
		"unknown key":       map[string]any{"name": "Director", "id": 2},
		"no currency":       map[string]any{"amount": 5000},
		"no amount":         map[string]any{"currency": map[string]any{"code": "USD"}},
		"text amount":       amountLimit("5000", "USD"),
		"negative amount":   amountLimit(-1, "USD"),
		"blank currency":    amountLimit(1, " "),
		"text currency":     map[string]any{"amount": 1, "currency": "USD"},
		"unknown currency key": map[string]any{
			"amount": 1, "currency": map[string]any{"code": "USD", "id": 1},
		},
	}
	wrongAddresses = map[string]any{
		"text":        "HQ",
		"empty":       map[string]any{},
		"both":        map[string]any{"id": 7, "name": "HQ"},
		"unknown key": map[string]any{"city": "Paris"},
		"extra key":   map[string]any{"id": 7, "city": "Paris"},
		"text id":     map[string]any{"id": "7"},
		"zero id":     map[string]any{"id": 0},
		"decimal id":  map[string]any{"id": 7.5},
		"huge id":     map[string]any{"id": 1e300},
		"blank name":  map[string]any{"name": ""},
	}
)

func TestCreateAccountRejectsWrongShapes(t *testing.T) {
	cases := map[string]map[string]any{
		"expense-user":                {"text": "true", "number": 1},
		"department":                  {"boolean": true, "map": map[string]any{"name": "Finance"}},
		"employee-payment-channel":    {"number": 1},
		"default-address":             wrongAddresses,
		"expense-self-approval-limit": wrongLimits,
		"expense-approval-limit":      wrongLimits,
		"invoice-approval-limit":      wrongLimits,
		"requisition-approval-limit":  wrongLimits,
		"roles": {
			"text": "10", "name": []any{"Buyer"}, "blank": []any{""}, "zero": []any{"0"}, "negative": []any{-1}, "decimal": []any{1.5},
			"map": []any{map[string]any{"id": 10}}, "too large": []any{"99999999999999999999"},
		},
		"content-groups": {"text": "1", "blank": []any{"1", " "}, "zero": []any{0}, "boolean": []any{true}},
	}
	c, fake := newFakeCoupa(t, http.StatusCreated, `{}`)
	for key, values := range cases {
		for name, value := range values {
			t.Run(key+"/"+name, func(t *testing.T) {
				err := createAccount(context.Background(), t, c, map[string]any{key: value})
				require.Equal(t, codes.InvalidArgument, status.Code(err))
				require.ErrorContains(t, err, key)
			})
		}
	}
	requests, _ := fake.recorded()
	require.Empty(t, requests)
}

func TestCreateAccountWarnings(t *testing.T) {
	const created = `{"id":5,"login":"john","email":"john@example.com","active":true`

	tests := []struct {
		name     string
		fields   map[string]any
		response string
		expected []string
	}{
		{"nothing to warn about", map[string]any{"manager.login": "jane"}, created + `}`, nil},
		{
			"unsupported keys, without their values",
			map[string]any{"manager": "secret-one", "cost_center": "secret-two", "manager.login": "jane"},
			created + `}`,
			[]string{`"fields":["cost_center","manager"]`},
		},
		{
			"applied limit",
			map[string]any{"invoice-approval-limit": map[string]any{"name": "5,000.00 USD"}},
			created + `,"invoice-approval-limit":` + directorLimit + `}`,
			nil,
		},
		{
			"purchasing kept by Coupa",
			map[string]any{"purchasing-user": false},
			created + `,"purchasing-user":true}`,
			[]string{`Coupa assigns it when the user has no other license","user_id":5,"fields":["purchasing-user"]`},
		},
		{"purchasing off applied", map[string]any{"purchasing-user": false}, created + `,"purchasing-user":false}`, nil},
		{"purchasing not requested", nil, created + `,"purchasing-user":true}`, nil},
		{
			"ignored custom fields, without their values",
			map[string]any{"custom-fields": map[string]any{"cost_center": "secret", "blank": "secret", "nope": "secret", "Cost-Center": "secret"}},
			created + `,"custom-fields":{"cost-center":"x","blank":""}}`,
			[]string{`Coupa ignored some custom fields; check that the names exist in Coupa","user_id":5,"custom_fields":["Cost-Center","nope"]`},
		},
		{"custom fields missing from the response", map[string]any{"custom-fields": map[string]any{"nope": "x"}}, created + `}`, nil},
		{
			"ignored and unconfirmed limits",
			map[string]any{
				"invoice-approval-limit": map[string]any{"name": "Nope"}, "expense-approval-limit": map[string]any{"name": "Director"},
				"requisition-approval-limit": map[string]any{"name": "Director"}, "expense-self-approval-limit": amountLimit(5000, "USD"),
			},
			created + `,"invoice-approval-limit":` + directorLimit + `,"requisition-approval-limit":"odd","expense-self-approval-limit":` + directorLimit + `}`,
			[]string{
				`did not apply some approval limits; check that they exist in Coupa","user_id":5,"fields":["invoice-approval-limit"]`,
				`does not confirm some approval limits; check that they exist in Coupa","user_id":5,"fields":["expense-approval-limit","requisition-approval-limit"]`,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, logs := loggingContext()
			c, _ := newFakeCoupa(t, http.StatusCreated, test.response)
			require.NoError(t, createAccount(ctx, t, c, test.fields))

			require.Equal(t, len(test.expected), strings.Count(logs.String(), "\n"), logs.String())
			for _, expected := range test.expected {
				require.Contains(t, logs.String(), expected)
			}
			require.NotContains(t, logs.String(), "secret")
		})
	}
}

func TestEnableAndDisableUserBody(t *testing.T) {
	args := profile(t, map[string]any{"user_id": "42"})

	c, fake := newFakeCoupa(t, http.StatusOK, `{"id":42,"active":true}`)
	_, _, err := c.enableUser(context.Background(), args)
	require.NoError(t, err)
	_, _, err = c.disableUser(context.Background(), args)
	require.NoError(t, err)

	_, writes := fake.recorded()
	require.Equal(t, []string{`PUT /api/users/42 {"active":true}`, `PUT /api/users/42 {"active":false}`}, writes)
}

func TestUpdateUserBody(t *testing.T) {
	tests := []struct {
		name     string
		args     map[string]any
		response string
		expected string
	}{
		{
			"every field",
			map[string]any{
				"manager_login": " jane ", "employee_number": "E1", "default_currency": "CAD", "default_account_type": "Corporate",
				"default_address": map[string]any{"id": 7}, "employee_payment_channel": "ERP", "expense_approval_limit": map[string]any{"name": "Director"},
				"invoice_approval_limit": amountLimit(5000, "USD"), "requisition_approval_limit": map[string]any{"name": "5,000.00 USD"},
				"purchasing_user": true, "custom_fields": map[string]any{"cost-center": "CC-1", "remote": false, "desk": 0, "blank": " ", "null": nil},
			},
			`{"id":42,"purchasing-user":true,"custom-fields":{"cost-center":"CC-1","remote":false,"desk":"0.0"},` +
				`"expense-approval-limit":` + directorLimit + `,"invoice-approval-limit":` + directorLimit + `,"requisition-approval-limit":` + directorLimit + `}`,
			`{"manager":{"login":"jane"},"employee-number":"E1","default-currency":{"code":"CAD"},"default-account-type":{"name":"Corporate"},` +
				`"default-address":{"id":7},"employee-payment-channel":"ERP","expense-approval-limit":{"name":"Director"},` +
				`"invoice-approval-limit":{"amount":5000,"currency":{"code":"USD"}},"requisition-approval-limit":{"name":"5,000.00 USD"},` +
				`"purchasing-user":true,"custom-fields":{"cost-center":"CC-1","desk":0,"remote":false}}`,
		},
		{"purchasing off applied", map[string]any{"purchasing_user": false}, `{"id":42,"purchasing-user":false}`, `{"purchasing-user":false}`},
		{
			"zero amount",
			map[string]any{"invoice_approval_limit": amountLimit(0, "USD")},
			`{"invoice-approval-limit":{"name":"None","amount":"0.00","currency":{"code":"USD"}}}`,
			`{"invoice-approval-limit":{"amount":0,"currency":{"code":"USD"}}}`,
		},
		{
			"blank and null arguments are omitted",
			map[string]any{"manager_login": "", "default_currency": " ", "default_address": nil, "custom_fields": map[string]any{}, "employee_number": "E1"},
			`{"id":42}`,
			`{"employee-number":"E1"}`,
		},
		{
			"custom field names with underscores or hyphens, one still blank in Coupa",
			map[string]any{"custom_fields": map[string]any{"cost_center": "CC-1", "desk-number": 42, "qa-text": "x"}},
			`{"id":42,"custom-fields":{"cost-center":"CC-1","desk-number":"42.0","qa-text":"","other":""}}`,
			`{"custom-fields":{"cost_center":"CC-1","desk-number":42,"qa-text":"x"}}`,
		},
		{
			"purchasing not requested",
			map[string]any{"employee_number": "E1"},
			`{"id":42,"purchasing-user":true}`,
			`{"employee-number":"E1"}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, fake := newFakeCoupa(t, http.StatusOK, test.response)
			test.args["user_id"] = "42"
			response, _, err := c.updateUser(context.Background(), profile(t, test.args))
			require.NoError(t, err)
			require.True(t, response.GetFields()[successKey].GetBoolValue())

			_, writes := fake.recorded()
			require.Equal(t, []string{"PUT /api/users/42 " + test.expected}, writes)
		})
	}
}

func TestUpdateUserRejectsInvalidArguments(t *testing.T) {
	cases := map[string]map[string]any{
		"manager_login":              {"number": 1, "map": map[string]any{"login": "jane"}},
		"employee_number":            {"number": 1},
		"default_currency":           {"map": map[string]any{"code": "USD"}},
		"default_account_type":       {"boolean": true},
		"default_address":            wrongAddresses,
		"employee_payment_channel":   {"list": []any{"ERP"}},
		"expense_approval_limit":     wrongLimits,
		"invoice_approval_limit":     wrongLimits,
		"requisition_approval_limit": wrongLimits,
		"purchasing_user":            {"text": "true"},
		"custom_fields":              {"text": "x", "list": []any{}},
	}
	c, fake := newFakeCoupa(t, http.StatusOK, `{}`)
	for key, values := range cases {
		for name, value := range values {
			t.Run(key+"/"+name, func(t *testing.T) {
				// The valid employee number shows that a bad field stops the whole call.
				args := map[string]any{"user_id": "42", "employee_number": "E1", key: value}
				_, _, err := c.updateUser(context.Background(), profile(t, args))
				require.Equal(t, codes.InvalidArgument, status.Code(err))
				require.ErrorContains(t, err, key)
			})
		}
	}

	for name, args := range map[string]map[string]any{
		"no fields":           {"user_id": "42"},
		"only blank fields":   {"user_id": "42", "manager_login": " ", "custom_fields": map[string]any{"cost-center": ""}},
		"only unknown fields": {"user_id": "42", "manager": "jane"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := c.updateUser(context.Background(), profile(t, args))
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
	_, _, err := c.updateUser(context.Background(), nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	requests, _ := fake.recorded()
	require.Empty(t, requests)
}

func TestUpdateUserID(t *testing.T) {
	reference := func(resourceType, resource any) map[string]any {
		return map[string]any{"resource_type_id": resourceType, "resource_id": resource}
	}
	tests := []struct {
		name        string
		userID      any
		expectedErr string
	}{
		{"text", "42", ""},
		{"number", 42, ""},
		{"reference", reference("user", "42"), ""},
		{"null", nil, "user_id is required"},
		{"blank", " ", "must be a Coupa user or a positive integer ID"},
		{"login", "john", "must be a Coupa user or a positive integer ID"},
		{"negative text", "-1", "must be a Coupa user or a positive integer ID"},
		{"zero", 0, "must be a Coupa user or a positive integer ID"},
		{"decimal", 42.5, "must be a Coupa user or a positive integer ID"},
		{"boolean", true, "must be a Coupa user or a positive integer ID"},
		{"list", []any{"42"}, "must be a Coupa user or a positive integer ID"},
		{"other resource type", reference("role", "42"), `must refer to a resource of type "user", not "role"`},
		{"reference to a login", reference("user", "john"), `"resource_id" must be a positive integer ID`},
		{"reference without type", map[string]any{"resource_id": "42"}, `must have "resource_type_id" and "resource_id" as text`},
		{"reference with a numeric ID", reference("user", 42), `must have "resource_type_id" and "resource_id" as text`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, fake := newFakeCoupa(t, http.StatusOK, `{"id":42}`)
			_, _, err := c.updateUser(context.Background(), profile(t, map[string]any{"user_id": test.userID, "employee_number": "E1"}))
			requests, writes := fake.recorded()
			if test.expectedErr != "" {
				require.Equal(t, codes.InvalidArgument, status.Code(err))
				require.ErrorContains(t, err, test.expectedErr)
				require.Empty(t, requests)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{`PUT /api/users/42 {"employee-number":"E1"}`}, writes)
		})
	}
}

func TestUpdateUserReportsIgnoredAttributes(t *testing.T) {
	tests := []struct {
		name        string
		args        map[string]any
		response    string
		contains    []string
		notContains []string
	}{
		{
			"ignored limit with another field",
			map[string]any{"employee_number": "E1", "invoice_approval_limit": map[string]any{"name": "Nope"}},
			`{"invoice-approval-limit":` + directorLimit + `}`,
			[]string{"did not apply invoice_approval_limit", "Coupa accepted the rest of the call"},
			[]string{"could not confirm"},
		},
		{
			"ignored limit alone",
			map[string]any{"invoice_approval_limit": amountLimit(7000, "USD")},
			`{"invoice-approval-limit":` + directorLimit + `}`,
			[]string{"did not apply invoice_approval_limit"},
			[]string{"rest of the call"},
		},
		{
			"limit missing from the response",
			map[string]any{"employee_number": "E1", "expense_approval_limit": map[string]any{"name": "Director"}},
			`{"id":42}`,
			[]string{"could not confirm expense_approval_limit", "check that the limit exists in Coupa", "Coupa accepted the rest of the call"},
			[]string{"did not apply"},
		},
		{
			"ignored, unconfirmed and applied limits",
			map[string]any{
				"expense_approval_limit": map[string]any{"name": "Nope"}, "invoice_approval_limit": map[string]any{"name": "Director"},
				"requisition_approval_limit": map[string]any{"name": "Director"},
			},
			`{"expense-approval-limit":` + directorLimit + `,"invoice-approval-limit":null,"requisition-approval-limit":` + directorLimit + `}`,
			[]string{"did not apply expense_approval_limit,", "could not confirm invoice_approval_limit ", "Coupa accepted the rest of the call"},
			[]string{"requisition_approval_limit"},
		},
		{
			"purchasing kept by Coupa",
			map[string]any{"purchasing_user": false},
			`{"id":42,"purchasing-user":true}`,
			[]string{"did not apply purchasing_user", "keeps the Purchasing license when the user has no other license"},
			[]string{"could not confirm", "rest of the call"},
		},
		{
			"purchasing on not applied",
			map[string]any{"purchasing_user": true},
			`{"id":42,"purchasing-user":false}`,
			[]string{"did not apply purchasing_user"},
			[]string{"keeps the Purchasing license"},
		},
		{
			"purchasing missing from the response",
			map[string]any{"purchasing_user": false, "employee_number": "E1"},
			`{"id":42}`,
			[]string{"could not confirm purchasing_user", "Coupa accepted the rest of the call"},
			[]string{"did not apply", "limit"},
		},
		{
			"purchasing of an unexpected type",
			map[string]any{"purchasing_user": false},
			`{"id":42,"purchasing-user":"no"}`,
			[]string{"could not confirm purchasing_user"},
			[]string{"did not apply"},
		},
		{
			"one good and one ignored custom field",
			map[string]any{"custom_fields": map[string]any{"cost_center": "CC-1", "nope": "x"}},
			`{"id":42,"custom-fields":{"cost-center":"CC-1"}}`,
			[]string{"ignored these custom_fields", "exist in Coupa: nope", "Coupa accepted the rest of the call"},
			[]string{"cost_center", "could not confirm"},
		},
		{
			"custom field in the wrong case",
			map[string]any{"custom_fields": map[string]any{"QA-Text": "x"}},
			`{"id":42,"custom-fields":{"qa-text":""}}`,
			[]string{"exist in Coupa: QA-Text"},
			[]string{"rest of the call"},
		},
		{
			"custom fields missing from the response",
			map[string]any{"custom_fields": map[string]any{"cost-center": "CC-1"}, "employee_number": "E1"},
			`{"id":42}`,
			[]string{"could not confirm custom_fields", "Coupa accepted the rest of the call"},
			[]string{"ignored"},
		},
		{
			"null custom fields in the response",
			map[string]any{"custom_fields": map[string]any{"cost-center": "CC-1"}},
			`{"id":42,"custom-fields":null}`,
			[]string{"could not confirm custom_fields"},
			[]string{"ignored", "rest of the call"},
		},
		{
			"limit, purchasing and custom field in one error",
			map[string]any{"purchasing_user": false, "invoice_approval_limit": map[string]any{"name": "Nope"}, "custom_fields": map[string]any{"b": 1, "a": 1}},
			`{"id":42,"purchasing-user":true,"custom-fields":{},"invoice-approval-limit":` + directorLimit + `}`,
			[]string{"did not apply invoice_approval_limit", "did not apply purchasing_user", "exist in Coupa: a, b"},
			[]string{"rest of the call"},
		},
		{
			"purchasing and a limit in one error",
			map[string]any{"purchasing_user": false, "invoice_approval_limit": map[string]any{"name": "Nope"}},
			`{"id":42,"purchasing-user":true}`,
			[]string{"could not confirm invoice_approval_limit", "did not apply purchasing_user"},
			[]string{"rest of the call"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, _ := newFakeCoupa(t, http.StatusOK, test.response)
			test.args["user_id"] = "42"
			response, _, err := c.updateUser(context.Background(), profile(t, test.args))
			require.Equal(t, codes.FailedPrecondition, status.Code(err))
			require.Nil(t, response)
			for _, text := range test.contains {
				require.ErrorContains(t, err, text)
			}
			for _, text := range test.notContains {
				require.NotContains(t, err.Error(), text)
			}
		})
	}
}

func TestUpdateUserReturnsCoupaError(t *testing.T) {
	c, _ := newFakeCoupa(t, http.StatusBadRequest, `{"errors":{"user":["Manager is invalid"],"warnings":null}}`)
	_, _, err := c.updateUser(context.Background(), profile(t, map[string]any{"user_id": "42", "manager_login": "nobody"}))
	require.ErrorContains(t, err, "Manager is invalid")
}

func TestUpdateUserWarnsAboutUnknownArguments(t *testing.T) {
	ctx, logs := loggingContext()
	c, _ := newFakeCoupa(t, http.StatusOK, `{"id":42}`)
	_, _, err := c.updateUser(ctx, profile(t, map[string]any{"user_id": "42", "employee_number": "E1", "manager": "secret"}))
	require.NoError(t, err)
	require.Contains(t, logs.String(), `"arguments":["manager"]`)
	require.NotContains(t, logs.String(), "secret")
}

func TestUpdateUserSchema(t *testing.T) {
	ctx := context.Background()
	manager := actions.NewActionManager(ctx)
	require.NoError(t, (&Connector{}).GlobalActions(ctx, manager))
	_, _, err := manager.GetActionSchema(ctx, ActionUpdateUser)
	require.NoError(t, err)

	require.Equal(t, []v2.ActionType{v2.ActionType_ACTION_TYPE_ACCOUNT_UPDATE_PROFILE}, updateUserAction.GetActionType())

	kinds := map[string]any{}
	for _, argument := range updateUserAction.GetArguments() {
		kinds[argument.GetName()] = argument.GetField()
		require.Equal(t, argument.GetName() == "user_id", argument.GetIsRequired())
	}
	user := &config.Field_ResourceIdField{ResourceIdField: &config.ResourceIdField{Rules: &config.ResourceIDRules{AllowedResourceTypeIds: []string{"user"}}}}
	text, object := &config.Field_StringField{}, &config.Field_StringMapField{}
	require.Equal(t, map[string]any{
		"user_id": user, "manager_login": text, "employee_number": text, "default_currency": text, "default_account_type": text,
		"default_address": object, "employee_payment_channel": text, "expense_approval_limit": object, "invoice_approval_limit": object,
		"requisition_approval_limit": object, "purchasing_user": &config.Field_BoolField{}, "custom_fields": object,
	}, kinds)
}

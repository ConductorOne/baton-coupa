package connector

import (
	"context"
	"fmt"
	"strings"

	"github.com/conductorone/baton-coupa/pkg/connector/client"
	config "github.com/conductorone/baton-sdk/pb/c1/config/v1"
	v2 "github.com/conductorone/baton-sdk/pb/c1/connector/v2"
	"github.com/conductorone/baton-sdk/pkg/actions"
	"github.com/conductorone/baton-sdk/pkg/annotations"
	"github.com/grpc-ecosystem/go-grpc-middleware/logging/zap/ctxzap"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

const ActionUpdateUser = "update_user"

// Arguments of update_user.
const (
	argUserID                   = "user_id"
	argManagerLogin             = "manager_login"
	argEmployeeNumber           = "employee_number"
	argDefaultCurrency          = "default_currency"
	argDefaultAccountType       = "default_account_type"
	argDefaultAddress           = "default_address"
	argEmployeePaymentChannel   = "employee_payment_channel"
	argExpenseApprovalLimit     = "expense_approval_limit"
	argInvoiceApprovalLimit     = "invoice_approval_limit"
	argRequisitionApprovalLimit = "requisition_approval_limit"
	argPurchasingUser           = "purchasing_user"
	argCustomFields             = "custom_fields"
)

var updateUserAction = &v2.BatonActionSchema{
	Name:        ActionUpdateUser,
	DisplayName: "Update User",
	Description: "Updates attributes of an existing Coupa user. Attributes that are not provided keep their value",
	Arguments: []*config.Field{
		{
			Name:        argUserID,
			DisplayName: "User ID",
			Description: "The numeric ID of the user to update",
			// Not a resource reference field: C1 resolves text in one as the ID of a
			// C1 account, so a Coupa ID would not reach the connector.
			Field:      &config.Field_StringField{},
			IsRequired: true,
		},
		stringArgument(argManagerLogin, "Manager login", "Login of the user's manager in Coupa"),
		stringArgument(argEmployeeNumber, "Employee number", "Employee number, unique in Coupa"),
		stringArgument(argDefaultCurrency, "Default currency", "ISO code of the default currency, such as USD"),
		stringArgument(argDefaultAccountType, "Default account type", "Name of the default Coupa account type"),
		mapArgument(argDefaultAddress, "Default address", `Coupa address, by ID or name: {"id": 7} or {"name": "HQ"}`),
		stringArgument(argEmployeePaymentChannel, "Employee payment channel", "Coupa payment channel: ERP or CoupaPay"),
		mapArgument(argExpenseApprovalLimit, "Expense approval limit", approvalLimitDescription),
		mapArgument(argInvoiceApprovalLimit, "Invoice approval limit", approvalLimitDescription),
		mapArgument(argRequisitionApprovalLimit, "Requisition approval limit", approvalLimitDescription),
		{
			Name:        argPurchasingUser,
			DisplayName: "Purchasing user",
			Description: "Whether the user has the Coupa Purchasing license",
			Field:       &config.Field_BoolField{},
		},
		mapArgument(argCustomFields, "Custom fields", "Coupa custom user field names and values. Custom fields that are not included keep their value"),
	},
	ReturnTypes: []*config.Field{
		{
			Name:        successKey,
			DisplayName: "Success",
			Description: "Indicates whether the user was successfully updated",
			Field:       &config.Field_BoolField{},
		},
	},
	ActionType: []v2.ActionType{
		v2.ActionType_ACTION_TYPE_ACCOUNT_UPDATE_PROFILE,
	},
}

func stringArgument(name, displayName, description string) *config.Field {
	return &config.Field{
		Name:        name,
		DisplayName: displayName,
		Description: description,
		Field:       &config.Field_StringField{},
	}
}

func mapArgument(name, displayName, description string) *config.Field {
	return &config.Field{
		Name:        name,
		DisplayName: displayName,
		Description: description,
		Field:       &config.Field_StringMapField{},
	}
}

// newUpdateUserRequest maps the action arguments onto the Coupa user attributes.
// It also returns the names of the arguments that set an attribute.
func newUpdateUserRequest(args userFields) (*client.UpdateUserAttributesRequest, []string, error) {
	request := &client.UpdateUserAttributesRequest{}
	var set []string

	texts := []struct {
		key   string
		apply func(value string)
	}{
		{argManagerLogin, func(value string) { request.Manager = &client.UserReference{Login: value} }},
		{argEmployeeNumber, func(value string) { request.EmployeeNumber = value }},
		{argDefaultCurrency, func(value string) { request.DefaultCurrency = &client.CurrencyReference{Code: value} }},
		{argDefaultAccountType, func(value string) { request.DefaultAccountType = &client.NamedReference{Name: value} }},
		{argEmployeePaymentChannel, func(value string) { request.EmployeePaymentChannel = value }},
	}
	for _, text := range texts {
		value, err := args.text(text.key)
		if err != nil {
			return nil, nil, err
		}
		if value != "" {
			text.apply(value)
			set = append(set, text.key)
		}
	}

	limits := []struct {
		key    string
		target **client.ApprovalLimitReference
	}{
		{argExpenseApprovalLimit, &request.ExpenseApprovalLimit},
		{argInvoiceApprovalLimit, &request.InvoiceApprovalLimit},
		{argRequisitionApprovalLimit, &request.RequisitionApprovalLimit},
	}
	for _, limit := range limits {
		value, err := args.approvalLimit(limit.key)
		if err != nil {
			return nil, nil, err
		}
		if value != nil {
			*limit.target = value
			set = append(set, limit.key)
		}
	}

	var err error
	if request.DefaultAddress, err = args.address(argDefaultAddress); err != nil {
		return nil, nil, err
	}
	if request.DefaultAddress != nil {
		set = append(set, argDefaultAddress)
	}

	if request.PurchasingUser, err = args.boolean(argPurchasingUser); err != nil {
		return nil, nil, err
	}
	if request.PurchasingUser != nil {
		set = append(set, argPurchasingUser)
	}

	customFields, err := args.object(argCustomFields)
	if err != nil {
		return nil, nil, err
	}
	request.CustomFields = nonEmptyValues(customFields)
	if len(request.CustomFields) > 0 {
		set = append(set, argCustomFields)
	}

	if len(set) == 0 {
		return nil, nil, status.Error(codes.InvalidArgument, "baton-coupa: update_user needs at least one attribute to change")
	}
	return request, set, nil
}

// nonEmptyValues drops null and blank text values: as in the other arguments,
// an empty value leaves the attribute unchanged instead of clearing it.
func nonEmptyValues(object *structpb.Struct) map[string]any {
	values := object.AsMap()
	for key, value := range values {
		text, isText := value.(string)
		if value == nil || (isText && strings.TrimSpace(text) == "") {
			delete(values, key)
		}
	}
	return values
}

// updateUserID reads user_id: a reference to a user resource, a text ID or a
// number. enable_user and disable_user accept only the text ID.
func updateUserID(args *structpb.Struct) (int, error) {
	value, ok := userFields(args.GetFields()).lookup(argUserID)
	if !ok {
		return 0, invalidField(argUserID, "is required")
	}

	if id, ok := positiveInteger(value); ok {
		return id, nil
	}
	if id, ok := positiveIntegerText(strings.TrimSpace(value.GetStringValue())); ok {
		return id, nil
	}
	if value.GetStructValue() == nil {
		return 0, invalidField(argUserID, "must be a Coupa user or a positive integer ID")
	}

	reference, ok := actions.GetResourceIDArg(args, argUserID)
	if !ok {
		return 0, invalidField(argUserID, `must have "resource_type_id" and "resource_id" as text`)
	}
	if reference.GetResourceType() != userResourceType.Id {
		return 0, invalidField(argUserID, fmt.Sprintf("must refer to a resource of type %q, not %q", userResourceType.Id, reference.GetResourceType()))
	}
	id, ok := positiveIntegerText(strings.TrimSpace(reference.GetResource()))
	if !ok {
		return 0, invalidField(argUserID, `"resource_id" must be a positive integer ID`)
	}
	return id, nil
}

func (c *Connector) updateUser(ctx context.Context, args *structpb.Struct) (*structpb.Struct, annotations.Annotations, error) {
	l := ctxzap.Extract(ctx)

	userID, err := updateUserID(args)
	if err != nil {
		return nil, nil, err
	}

	known := make(map[string]struct{}, len(updateUserAction.GetArguments()))
	for _, argument := range updateUserAction.GetArguments() {
		known[argument.GetName()] = struct{}{}
	}
	if unknown := unknownKeys(args.GetFields(), known); len(unknown) > 0 {
		l.Warn("baton-coupa: ignoring arguments that update_user does not support", zap.Strings("arguments", unknown))
	}

	request, set, err := newUpdateUserRequest(args.GetFields())
	if err != nil {
		return nil, nil, err
	}

	l.Debug("updating user", zap.Int("userId", userID), zap.Strings("arguments", set))

	annos := annotations.New()
	response, rateLimit, err := c.client.UpdateUserAttributes(ctx, userID, request)
	annos.WithRateLimiting(rateLimit)
	if err != nil {
		l.Error("failed to update user", zap.Int("userId", userID), zap.Error(err))
		return nil, annos, fmt.Errorf("baton-coupa: failed to update user %d: %w", userID, err)
	}

	if err := updateResultError(userID, request, response, len(set)); err != nil {
		return nil, annos, err
	}

	return createActionResponse(true), annos, nil
}

// updateResultError reports the attributes that Coupa ignored, or may have
// ignored, in an update it accepted. It returns nil when the response shows
// every requested approval limit, the requested Purchasing license and every
// requested custom field name.
func updateResultError(
	userID int,
	request *client.UpdateUserAttributesRequest,
	response *client.UpdateUserAttributesResponse,
	setCount int,
) error {
	notApplied, unconfirmed := checkLimits([]limitCheck{
		{argExpenseApprovalLimit, request.ExpenseApprovalLimit, response.ExpenseApprovalLimit},
		{argInvoiceApprovalLimit, request.InvoiceApprovalLimit, response.InvoiceApprovalLimit},
		{argRequisitionApprovalLimit, request.RequisitionApprovalLimit, response.RequisitionApprovalLimit},
	})
	affected := len(notApplied) + len(unconfirmed)

	var problems []string
	if len(notApplied) > 0 {
		problems = append(problems, fmt.Sprintf("Coupa did not apply %s, check that the limit exists in Coupa", strings.Join(notApplied, ", ")))
	}
	if len(unconfirmed) > 0 {
		problems = append(problems, fmt.Sprintf(
			"could not confirm %s because the Coupa response does not include the limit, check that the limit exists in Coupa",
			strings.Join(unconfirmed, ", "),
		))
	}

	if request.PurchasingUser != nil {
		purchasing := responseFlag(response.PurchasingUser)
		var problem string
		switch {
		case purchasing == nil:
			problem = fmt.Sprintf("could not confirm %s because the Coupa response does not include it", argPurchasingUser)
		case *purchasing == *request.PurchasingUser:
		case *purchasing:
			problem = fmt.Sprintf("Coupa did not apply %s, it keeps the Purchasing license when the user has no other license", argPurchasingUser)
		default:
			problem = fmt.Sprintf("Coupa did not apply %s", argPurchasingUser)
		}
		if problem != "" {
			problems = append(problems, problem)
			affected++
		}
	}

	if len(request.CustomFields) > 0 {
		missing, ok := missingCustomFields(request.CustomFields, response.CustomFields)
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("could not confirm %s because the Coupa response does not include them", argCustomFields))
			affected++
		case len(missing) > 0:
			problems = append(problems, fmt.Sprintf("Coupa ignored these %s, check that the names exist in Coupa: %s", argCustomFields, strings.Join(missing, ", ")))
			// With at least one existing name, the argument is also part of the accepted rest.
			if len(missing) == len(request.CustomFields) {
				affected++
			}
		}
	}

	if len(problems) == 0 {
		return nil
	}
	// Accepted, not applied: the values of the other fields are not compared.
	if setCount > affected {
		problems = append(problems, "Coupa accepted the rest of the call")
	}
	return status.Errorf(codes.FailedPrecondition, "baton-coupa: update of user %d: %s", userID, strings.Join(problems, "; "))
}

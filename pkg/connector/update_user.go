package connector

import (
	"context"
	"fmt"
	"strings"

	"github.com/conductorone/baton-coupa/pkg/connector/client"
	config "github.com/conductorone/baton-sdk/pb/c1/config/v1"
	v2 "github.com/conductorone/baton-sdk/pb/c1/connector/v2"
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
			Field:       &config.Field_StringField{},
			IsRequired:  true,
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

func (c *Connector) updateUser(ctx context.Context, args *structpb.Struct) (*structpb.Struct, annotations.Annotations, error) {
	l := ctxzap.Extract(ctx)

	userIdStr, userIdInt, err := extractAndValidateUserId(args)
	if err != nil {
		return nil, nil, status.Errorf(codes.InvalidArgument, "baton-coupa: %v", err)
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

	l.Debug("updating user", zap.String("userId", userIdStr), zap.Strings("arguments", set))

	annos := annotations.New()
	response, rateLimit, err := c.client.UpdateUserAttributes(ctx, userIdInt, request)
	annos.WithRateLimiting(rateLimit)
	if err != nil {
		l.Error("failed to update user", zap.String("userId", userIdStr), zap.Error(err))
		return nil, annos, fmt.Errorf("baton-coupa: failed to update user %s: %w", userIdStr, err)
	}

	if err := updateResultError(userIdStr, request, response, len(set)); err != nil {
		return nil, annos, err
	}

	return createActionResponse(true), annos, nil
}

// updateResultError reports the attributes that Coupa ignored, or may have
// ignored, in an update it accepted. It returns nil when the response shows
// every requested approval limit and the requested Purchasing license.
func updateResultError(
	userID string,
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

	if len(problems) == 0 {
		return nil
	}
	// Accepted is not the same as applied: Coupa also ignores unknown custom fields.
	if setCount > affected {
		problems = append(problems, "Coupa accepted the rest of the call")
	}
	return status.Errorf(codes.FailedPrecondition, "baton-coupa: update of user %s: %s", userID, strings.Join(problems, "; "))
}

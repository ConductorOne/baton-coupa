package client

import "encoding/json"

type ResourceId struct {
	Id int `json:"id"`
}

type Query struct {
	Query     string            `json:"query"`
	Variables map[string]string `json:"variables,omitempty"`
}

type UsersQueryResponse struct {
	Users []*User `json:"users"`
}

type GroupsQueryResponse struct {
	UserGroups []*Group `json:"userGroups"`
}

type RolesQueryResponse struct {
	Roles []*Role `json:"roles"`
}

type GroupMembersQueryResponse struct {
	UserGroups []struct {
		Id    int    `json:"id"`
		Name  string `json:"name"`
		Users []struct {
			Id int `json:"id"`
		} `json:"users"`
	} `json:"userGroups"`
}

type RoleGrantsQueryResponse struct {
	Users []struct {
		Id int `json:"id"`
	} `json:"users"`
}

type LicenseGrantsQueryResponse struct {
	Users []struct {
		Id int `json:"id"`
	} `json:"users"`
}

type User struct {
	ID       int    `json:"id"`
	Login    string `json:"login"`
	Email    string `json:"email"`
	Fullname string `json:"fullname"`
	Active   bool   `json:"active"`
}

type Group struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Active      bool    `json:"active"`
	CanApprove  bool    `json:"canApprove"`
}

type Role struct {
	Name        string  `json:"name"`
	ID          int     `json:"id"`
	Description *string `json:"description,omitempty"`
}

type License struct {
	Name        string
	ID          string
	Description string
}

type UserRoles struct {
	Id    int    `json:"id"`
	Roles []Role `json:"roles"`
}

type UserRolesResponse struct {
	Users []UserRoles `json:"users"`
}

type UserGroups struct {
	Id    int     `json:"id"`
	Group []Group `json:"userGroups"`
}

type UserGroupsResponse struct {
	Users []UserGroups `json:"users"`
}

type UserGroupsApiResponse struct {
	Id    int     `json:"id"`
	Group []Group `json:"user-groups"`
}

type UserRolesPutResponse struct {
	ResourceId
	Roles []Role `json:"roles"`
}

type UserLicenseResponse struct {
	Id                   int  `json:"id"`
	RiskAssessUser       bool `json:"risk-assess-user"`
	AicUser              bool `json:"aic-user"`
	PurchasingUser       bool `json:"purchasing-user"`
	ExpenseUser          bool `json:"expense-user"`
	SourcingUser         bool `json:"sourcing-user"`
	InventoryUser        bool `json:"inventory-user"`
	ContractsUser        bool `json:"contracts-user"`
	AnalyticsUser        bool `json:"analytics-user"`
	SpendGuardUser       bool `json:"spend-guard-user"`
	CcwUser              bool `json:"ccw-user"`
	SupplyChainUser      bool `json:"supply-chain-user"`
	TravelUser           bool `json:"travel-user"`
	TreasuryUser         bool `json:"treasury-user"`
	InvoicingUser        bool `json:"invoicing-user"`
	CategoryPlannerUser  bool `json:"category-planner-user"`
	CategoryStrategyUser bool `json:"category-strategy-user"`
	ClmAdvancedUser      bool `json:"clm-advanced-user"`
	CoupaNaviAiAgentUser bool `json:"coupa-navi-ai-agent-user"`
	IntakeUser           bool `json:"intake-user"`
}

type AccountGroup struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type AccountGroupsQueryResponse struct {
	AccountGroups []*AccountGroup `json:"accountGroups"`
}

type UserWithGroups struct {
	Id            int `json:"id"`
	AccountGroups []struct {
		Id int `json:"id"`
	} `json:"accountGroups"`
	ContentGroups []struct {
		Id int `json:"id"`
	} `json:"contentGroups"`
}

type UserGroupsQueryResponse struct {
	Users []UserWithGroups `json:"users"`
}

// UserAccountGroupsApiResponse is the REST response from PUT /api/users/{id}
// when updating account groups.
type UserAccountGroupsApiResponse struct {
	Id            int            `json:"id"`
	AccountGroups []AccountGroup `json:"account-groups"`
}

// ContentGroup represents a Coupa content group (also called business_group in the API).
// Content groups restrict user access to specific objects in Coupa.
// https://compass.coupa.com/en-us/products/product-documentation/integration-technical-documentation/the-coupa-core-api/resources/reference-data-resources/content-groups-api-(business_groups)
type ContentGroup struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type ContentGroupsQueryResponse struct {
	ContentGroups []*ContentGroup `json:"businessGroups"`
}

// UserContentGroupsApiResponse is the REST response from PUT /api/users/{id}
// when updating content groups.
type UserContentGroupsApiResponse struct {
	Id            int            `json:"id"`
	ContentGroups []ContentGroup `json:"content-groups"`
}

type UpdateUserRequest struct {
	Active bool `json:"active"`
}

type UpdateUserResponse struct {
	ID       int    `json:"id"`
	Email    string `json:"email"`
	Fullname string `json:"fullname"`
	Active   bool   `json:"active"`
}

// CreateUserRequest represents the request body for creating a user in Coupa.
// Reference: https://compass.coupa.com/en-us/products/product-documentation/integration-technical-documentation/the-coupa-core-api/resources/reference-data-resources/users-api-(users)
type CreateUserRequest struct {
	Login                string             `json:"login"`
	Email                string             `json:"email"`
	Firstname            string             `json:"firstname,omitempty"`
	Lastname             string             `json:"lastname,omitempty"`
	Active               bool               `json:"active"`
	SSOIdentifier        string             `json:"sso-identifier,omitempty"`
	EmployeeNumber       string             `json:"employee-number,omitempty"`
	Manager              *UserReference     `json:"manager,omitempty"`
	PurchasingUser       *bool              `json:"purchasing-user,omitempty"`
	InvoicingUser        *bool              `json:"invoicing-user,omitempty"`
	SourcingUser         *bool              `json:"sourcing-user,omitempty"`
	AccountSecurityType  *int               `json:"account-security-type,omitempty"`
	AuthenticationMethod string             `json:"authentication-method,omitempty"`
	DefaultLocale        string             `json:"default-locale,omitempty"`
	DefaultAccountType   *NamedReference    `json:"default-account-type,omitempty"`
	DefaultCurrency      *CurrencyReference `json:"default-currency,omitempty"`
	CustomFields         map[string]any     `json:"custom-fields,omitempty"`

	ExpenseUser              *bool                   `json:"expense-user,omitempty"`
	Department               *NamedReference         `json:"department,omitempty"`
	EmployeePaymentChannel   string                  `json:"employee-payment-channel,omitempty"`
	DefaultAddress           *ObjectReference        `json:"default-address,omitempty"`
	ExpenseSelfApprovalLimit *ApprovalLimitReference `json:"expense-self-approval-limit,omitempty"`
	ExpenseApprovalLimit     *ApprovalLimitReference `json:"expense-approval-limit,omitempty"`
	InvoiceApprovalLimit     *ApprovalLimitReference `json:"invoice-approval-limit,omitempty"`
	RequisitionApprovalLimit *ApprovalLimitReference `json:"requisition-approval-limit,omitempty"`
	Roles                    []ObjectReference       `json:"roles,omitempty"`
	ContentGroups            []ObjectReference       `json:"content-groups,omitempty"`
}

// UpdateUserAttributesRequest is a partial update of a Coupa user. Coupa keeps
// every attribute that is not in the body, so every field is omitted when unset.
// Do not add Active here: UpdateUserRequest always sends it.
type UpdateUserAttributesRequest struct {
	Manager                  *UserReference          `json:"manager,omitempty"`
	EmployeeNumber           string                  `json:"employee-number,omitempty"`
	DefaultCurrency          *CurrencyReference      `json:"default-currency,omitempty"`
	DefaultAccountType       *NamedReference         `json:"default-account-type,omitempty"`
	DefaultAddress           *ObjectReference        `json:"default-address,omitempty"`
	EmployeePaymentChannel   string                  `json:"employee-payment-channel,omitempty"`
	ExpenseApprovalLimit     *ApprovalLimitReference `json:"expense-approval-limit,omitempty"`
	InvoiceApprovalLimit     *ApprovalLimitReference `json:"invoice-approval-limit,omitempty"`
	RequisitionApprovalLimit *ApprovalLimitReference `json:"requisition-approval-limit,omitempty"`
	PurchasingUser           *bool                   `json:"purchasing-user,omitempty"`
	CustomFields             map[string]any          `json:"custom-fields,omitempty"`
}

// UpdateUserAttributesResponse holds the part of the updated user that tells
// whether Coupa applied the attributes that it can ignore with a 200.
type UpdateUserAttributesResponse struct {
	// Raw for the same reason as the approval limits.
	PurchasingUser json.RawMessage `json:"purchasing-user"`
	CustomFields   json.RawMessage `json:"custom-fields"`

	ApprovalLimitsResponse
}

// ApprovalLimitReference points at a Coupa approval limit, either by name or by
// amount and currency. Amount is a json.Number so that it is sent as written.
type ApprovalLimitReference struct {
	Name     string             `json:"name,omitempty"`
	Amount   json.Number        `json:"amount,omitempty"`
	Currency *CurrencyReference `json:"currency,omitempty"`
}

// ApprovalLimitsResponse carries the approval limits of a user response. They
// are kept raw because the write has already happened when they are read: an
// unexpected shape must not turn a successful write into a decoding error.
type ApprovalLimitsResponse struct {
	ExpenseSelfApprovalLimit json.RawMessage `json:"expense-self-approval-limit"`
	ExpenseApprovalLimit     json.RawMessage `json:"expense-approval-limit"`
	InvoiceApprovalLimit     json.RawMessage `json:"invoice-approval-limit"`
	RequisitionApprovalLimit json.RawMessage `json:"requisition-approval-limit"`
}

// ObjectReference points at a Coupa object by ID or by name.
type ObjectReference struct {
	ID   int    `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

type UserReference struct {
	Login string `json:"login,omitempty"`
}

type NamedReference struct {
	Name string `json:"name,omitempty"`
}

type CurrencyReference struct {
	Code string `json:"code,omitempty"`
}

// CreateUserResponse represents the response from creating a user in Coupa.
type CreateUserResponse struct {
	ID        int    `json:"id"`
	Login     string `json:"login"`
	Email     string `json:"email"`
	Firstname string `json:"firstname"`
	Lastname  string `json:"lastname"`
	Fullname  string `json:"fullname"`
	Active    bool   `json:"active"`

	// Raw for the same reason as the approval limits.
	PurchasingUser json.RawMessage `json:"purchasing-user"`
	CustomFields   json.RawMessage `json:"custom-fields"`

	ApprovalLimitsResponse
}

package client

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strings"
)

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

// ApprovalLimitOutcome says what a user response tells about a requested limit.
type ApprovalLimitOutcome int

const (
	// ApprovalLimitUnconfirmed means that the response does not say which limit the user has.
	ApprovalLimitUnconfirmed ApprovalLimitOutcome = iota
	// ApprovalLimitApplied means that the user has the requested limit.
	ApprovalLimitApplied
	// ApprovalLimitNotApplied means that the user has a different limit.
	ApprovalLimitNotApplied
)

var (
	decimalPattern        = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	groupedDecimalPattern = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+(\.[0-9]+)?$`)
	currencyCodePattern   = regexp.MustCompile(`^[A-Za-z]{3}$`)
)

// Outcome compares the requested limit with the one in a user response. Coupa
// answers 200 to a limit it ignored, so the status code is not enough.
//
// A name can resolve to a record with another name: "5,000.00 USD" selects the
// limit of that amount, whatever it is called. Such a name is compared by amount.
func (r *ApprovalLimitReference) Outcome(response json.RawMessage) ApprovalLimitOutcome {
	var got struct {
		Name     string          `json:"name"`
		Amount   json.RawMessage `json:"amount"`
		Currency struct {
			Code string `json:"code"`
		} `json:"currency"`
	}
	if len(response) == 0 || json.Unmarshal(response, &got) != nil {
		return ApprovalLimitUnconfirmed
	}

	var wantAmount *big.Rat
	var wantCurrency string
	if r.Name != "" {
		if strings.EqualFold(r.Name, strings.TrimSpace(got.Name)) {
			return ApprovalLimitApplied
		}
		wantAmount, wantCurrency = parseAmountName(r.Name)
		if wantAmount == nil {
			if got.Name == "" {
				return ApprovalLimitUnconfirmed
			}
			return ApprovalLimitNotApplied
		}
	} else {
		wantAmount = parseDecimal(r.Amount.String())
		if r.Currency != nil {
			wantCurrency = r.Currency.Code
		}
	}

	// Coupa sends the amount as a string; a bare number is read as well.
	gotAmount := parseDecimal(strings.Trim(string(got.Amount), `"`))
	if wantAmount == nil || gotAmount == nil || got.Currency.Code == "" {
		return ApprovalLimitUnconfirmed
	}
	if wantAmount.Cmp(gotAmount) == 0 && strings.EqualFold(wantCurrency, got.Currency.Code) {
		return ApprovalLimitApplied
	}
	return ApprovalLimitNotApplied
}

// parseAmountName reads a limit name such as "5,000.00 USD". It returns a nil
// amount when the name is not an amount followed by a currency code.
func parseAmountName(name string) (*big.Rat, string) {
	parts := strings.Fields(name)
	if len(parts) != 2 || !currencyCodePattern.MatchString(parts[1]) {
		return nil, ""
	}
	return parseDecimal(parts[0]), parts[1]
}

func parseDecimal(value string) *big.Rat {
	if groupedDecimalPattern.MatchString(value) {
		value = strings.ReplaceAll(value, ",", "")
	}
	if !decimalPattern.MatchString(value) {
		return nil
	}
	amount, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil
	}
	return amount
}

package client

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApprovalLimitReferenceOutcome(t *testing.T) {
	byName := func(name string) ApprovalLimitReference { return ApprovalLimitReference{Name: name} }
	byAmount := func(amount, currency string) ApprovalLimitReference {
		return ApprovalLimitReference{Amount: json.Number(amount), Currency: &CurrencyReference{Code: currency}}
	}
	const director = `{"id":2,"name":"Director","amount":"5000.00","currency":{"code":"USD"}}`

	tests := []struct {
		name      string
		requested ApprovalLimitReference
		response  string
		expected  ApprovalLimitOutcome
	}{
		{"same name", byName("Director"), director, ApprovalLimitApplied},
		{"same name in another case", byName("director"), director, ApprovalLimitApplied},
		{"other name", byName("Manager"), director, ApprovalLimitNotApplied},
		{"amount name with separator", byName("5,000.00 USD"), director, ApprovalLimitApplied},
		{"amount name without separator", byName("5000 USD"), director, ApprovalLimitApplied},
		{"amount name with another amount", byName("50,000.00 USD"), director, ApprovalLimitNotApplied},
		{"amount name with another currency", byName("5,000.00 CAD"), director, ApprovalLimitNotApplied},
		{"misplaced separator is not an amount", byName("50,00 USD"), director, ApprovalLimitNotApplied},
		{"same amount", byAmount("5000", "USD"), director, ApprovalLimitApplied},
		{"numeric amount in the response", byAmount("5000", "USD"), `{"name":"Director","amount":5000.0,"currency":{"code":"USD"}}`, ApprovalLimitApplied},
		{"zero amount", byAmount("0", "USD"), `{"name":"None","amount":"0.00","currency":{"code":"USD"}}`, ApprovalLimitApplied},
		{"other amount", byAmount("5000.01", "USD"), director, ApprovalLimitNotApplied},
		{"other currency", byAmount("5000", "CAD"), director, ApprovalLimitNotApplied},
		{"absent", byName("Director"), ``, ApprovalLimitUnconfirmed},
		{"null", byName("Director"), `null`, ApprovalLimitUnconfirmed},
		{"unexpected type", byName("Director"), `"Director"`, ApprovalLimitUnconfirmed},
		{"no name", byName("Director"), `{"id":2}`, ApprovalLimitUnconfirmed},
		{"no amount", byAmount("5000", "USD"), `{"id":2,"name":"Director"}`, ApprovalLimitUnconfirmed},
		{"no currency", byAmount("5000", "USD"), `{"id":2,"amount":"5000.00"}`, ApprovalLimitUnconfirmed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.expected, test.requested.Outcome(json.RawMessage(test.response)))
		})
	}
}

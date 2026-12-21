package models

import "time"

type IncomeStatementRow struct {
	DebitAccountName  string
	DebitAccountType  string
	CreditAccountName string
	CreditAccountType string
	AmountCT          []byte
	AmountIV          []byte
}

type Transaction struct {
	ID              int
	TransactionDate time.Time
	DebitAccountID  int // populated by QueryTransactions only
	DebitAccount    string
	CreditAccountID int // populated by QueryTransactions only
	CreditAccount   string
	DescriptionCT   []byte
	DescriptionIV   []byte
	AmountCT        []byte
	AmountIV        []byte
}

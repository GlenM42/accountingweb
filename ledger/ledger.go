// Package ledger holds the business logic for recording transactions. It is
// shared by the web handlers and the MCP server so both write identically.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"accountingweb/crypto"
	"accountingweb/db"
	"accountingweb/models"
)

// Validation errors. Their messages are safe to show to the user.
var (
	ErrSameAccount    = errors.New("debit and credit accounts must be different")
	ErrUnknownAccount = errors.New("one or both accounts do not exist or are not yours")
	ErrInvalidDate    = errors.New("date must be in YYYY-MM-DD format")
	ErrInvalidAmount  = errors.New("amount must be a positive number with at most 2 decimal places")
)

// IsValidationError reports whether err is caused by bad input rather than a
// server failure.
func IsValidationError(err error) bool {
	return errors.Is(err, ErrSameAccount) || errors.Is(err, ErrUnknownAccount) ||
		errors.Is(err, ErrInvalidDate) || errors.Is(err, ErrInvalidAmount)
}

// amountPattern accepts plain positive decimals with at most 2 decimal places,
// rejecting forms ParseFloat would allow such as "1e3", "NaN" or "-5".
var amountPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)

type NewTransaction struct {
	DebitAccountID  int
	CreditAccountID int
	Date            string // YYYY-MM-DD
	Amount          string // decimal, e.g. "12.50"
	Description     string
}

// AddTransaction validates t, inserts it, and updates both account balances in
// a single database transaction. Either everything is written or nothing is.
// It returns the new transaction's id.
func AddTransaction(ctx context.Context, userID int, dek []byte, t NewTransaction) (int, error) {
	if t.DebitAccountID == t.CreditAccountID {
		return 0, ErrSameAccount
	}
	if _, err := time.Parse(time.DateOnly, t.Date); err != nil {
		return 0, ErrInvalidDate
	}
	if !amountPattern.MatchString(t.Amount) {
		return 0, ErrInvalidAmount
	}
	amt, err := strconv.ParseFloat(t.Amount, 64)
	if err != nil || amt <= 0 {
		return 0, ErrInvalidAmount
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) // no-op after a successful Commit

	accounts, err := db.LockAccountsForUpdate(ctx, tx, userID, []int{t.DebitAccountID, t.CreditAccountID})
	if err != nil {
		return 0, err
	}
	if len(accounts) != 2 {
		return 0, ErrUnknownAccount
	}

	descCT, descIV, err := crypto.EncryptField(dek, t.Description)
	if err != nil {
		return 0, fmt.Errorf("encrypt description: %w", err)
	}
	amountCT, amountIV, err := crypto.EncryptField(dek, t.Amount)
	if err != nil {
		return 0, fmt.Errorf("encrypt amount: %w", err)
	}

	id, err := db.InsertTransaction(ctx, tx, userID, t.DebitAccountID, t.CreditAccountID, t.Date, descCT, descIV, amountCT, amountIV)
	if err != nil {
		return 0, err
	}

	for _, acct := range accounts {
		ct, iv, err := adjustedBalance(dek, acct, amt, acct.ID == t.DebitAccountID)
		if err != nil {
			return 0, err
		}
		if err := db.UpdateAccountBalance(ctx, tx, acct.ID, ct, iv); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	return id, nil
}

// adjustedBalance returns acct's encrypted balance after applying amt.
// A debit increases accounts whose normal side is debit (assets, expenses).
// A credit increases accounts whose normal side is credit (liabilities, equity,
// revenue). If the transaction side matches the normal side, add; otherwise
// subtract.
func adjustedBalance(dek []byte, acct models.Account, amt float64, isDebit bool) (ct, iv []byte, err error) {
	balanceStr, err := crypto.DecryptField(dek, acct.BalanceCT, acct.BalanceIV)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt balance for account %d: %w", acct.ID, err)
	}
	current, err := strconv.ParseFloat(balanceStr, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("parse balance for account %d: %w", acct.ID, err)
	}

	if isDebit == (acct.DebitOrCredit == "debit") {
		current += amt
	} else {
		current -= amt
	}

	ct, iv, err = crypto.EncryptField(dek, strconv.FormatFloat(current, 'f', 2, 64))
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt new balance for account %d: %w", acct.ID, err)
	}
	return ct, iv, nil
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"accountingweb/crypto"
	"accountingweb/db"
)

// MaxHistoryLimit caps how many transactions ListTransactions returns.
const MaxHistoryLimit = 100

var ErrInvalidFilter = errors.New("invalid filter")

type HistoryFilter struct {
	DateFrom  string   // inclusive, YYYY-MM-DD; empty = no lower bound
	DateTo    string   // inclusive, YYYY-MM-DD; empty = no upper bound
	AccountID int      // debit or credit side; 0 = any
	Search    string   // case-insensitive substring of the description
	MinAmount *float64 // inclusive
	MaxAmount *float64 // inclusive
	Limit     int      // 1..MaxHistoryLimit; 0 = MaxHistoryLimit
}

type HistoryEntry struct {
	ID              int
	Date            string
	DebitAccountID  int
	DebitAccount    string
	CreditAccountID int
	CreditAccount   string
	Description     string
	Amount          string // formatted with 2 decimals
}

// ListTransactions returns the user's most recent transactions matching f,
// newest first. Date and account filters run in SQL; description and amount
// filters run after decryption, since those columns are encrypted.
// more reports whether further matches exist beyond the limit.
func ListTransactions(ctx context.Context, userID int, dek []byte, f HistoryFilter) (entries []HistoryEntry, more bool, err error) {
	for _, d := range []string{f.DateFrom, f.DateTo} {
		if d != "" {
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return nil, false, fmt.Errorf("%w: dates must be YYYY-MM-DD", ErrInvalidFilter)
			}
		}
	}
	if f.Limit < 0 || f.Limit > MaxHistoryLimit {
		return nil, false, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalidFilter, MaxHistoryLimit)
	}
	if f.Limit == 0 {
		f.Limit = MaxHistoryLimit
	}
	search := strings.ToLower(strings.TrimSpace(f.Search))

	txs, err := db.QueryTransactions(ctx, userID, db.TransactionFilter{
		DateFrom: f.DateFrom, DateTo: f.DateTo, AccountID: f.AccountID,
	})
	if err != nil {
		return nil, false, err
	}

	entries = []HistoryEntry{}
	for _, t := range txs {
		amountStr, err := crypto.DecryptField(dek, t.AmountCT, t.AmountIV)
		if err != nil {
			return nil, false, fmt.Errorf("decrypt amount for tx %d: %w", t.ID, err)
		}
		amount, err := strconv.ParseFloat(amountStr, 64)
		if err != nil {
			return nil, false, fmt.Errorf("parse amount for tx %d: %w", t.ID, err)
		}
		if f.MinAmount != nil && amount < *f.MinAmount {
			continue
		}
		if f.MaxAmount != nil && amount > *f.MaxAmount {
			continue
		}

		desc, err := crypto.DecryptField(dek, t.DescriptionCT, t.DescriptionIV)
		if err != nil {
			return nil, false, fmt.Errorf("decrypt description for tx %d: %w", t.ID, err)
		}
		if search != "" && !strings.Contains(strings.ToLower(desc), search) {
			continue
		}

		if len(entries) == f.Limit {
			return entries, true, nil
		}
		entries = append(entries, HistoryEntry{
			ID:              t.ID,
			Date:            t.TransactionDate.Format(time.DateOnly),
			DebitAccountID:  t.DebitAccountID,
			DebitAccount:    t.DebitAccount,
			CreditAccountID: t.CreditAccountID,
			CreditAccount:   t.CreditAccount,
			Description:     desc,
			Amount:          strconv.FormatFloat(amount, 'f', 2, 64),
		})
	}
	return entries, false, nil
}

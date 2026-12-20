// Command accounting-mcp is a local MCP server (stdio transport) that lets an
// AI assistant record transactions. By design it exposes NO way to read
// balances, amounts or descriptions: only account names and an append-only
// "add transaction" tool.
//
// Credentials are read from the macOS login keychain, never from flags, env
// files or the MCP config, so the assistant driving this server never sees
// them. Create the items once (each command prompts for the secret):
//
//	security add-generic-password -s accounting-mcp -a username -w
//	security add-generic-password -s accounting-mcp -a password -w
//	security add-generic-password -s accounting-mcp -a database-url -w
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"

	"accountingweb/auth"
	"accountingweb/db"
	"accountingweb/ledger"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const keychainService = "accounting-mcp"

// Logs go to stderr: stdout is the MCP protocol channel.
var logger = log.New(os.Stderr, "accounting-mcp: ", log.LstdFlags)

// state is initialized lazily on the first tool call, so the server starts
// even when the database is unreachable (e.g. Tailscale is off) and recovers
// once it becomes reachable.
var (
	mu      sync.Mutex
	session *auth.Session
)

func getSession(ctx context.Context) (*auth.Session, error) {
	mu.Lock()
	defer mu.Unlock()
	if session != nil {
		return session, nil
	}

	username, err := keychain("username")
	if err != nil {
		return nil, err
	}
	password, err := keychain("password")
	if err != nil {
		return nil, err
	}

	if db.Pool == nil {
		dsn, err := keychain("database-url")
		if err != nil {
			return nil, err
		}
		if err := db.InitWithDSN(dsn); err != nil {
			logger.Printf("db init: %v", err)
			return nil, errors.New("cannot reach the database; is Tailscale on?")
		}
	}

	s, err := auth.Login(ctx, username, password)
	if err != nil {
		logger.Printf("login: %v", err)
		return nil, errors.New("login failed; check the keychain credentials")
	}
	session = s
	return session, nil
}

// keychain reads one secret from the macOS login keychain.
func keychain(account string) (string, error) {
	out, err := exec.Command("security", "find-generic-password",
		"-s", keychainService, "-a", account, "-w").Output()
	if err != nil {
		logger.Printf("keychain %q: %v", account, err)
		return "", fmt.Errorf("keychain item %q (service %q) not found", account, keychainService)
	}
	return strings.TrimRight(string(out), "\n"), nil
}

type listAccountsIn struct{}

type accountInfo struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type" jsonschema:"account type, e.g. asset, liability, equity, revenue, expense"`
	NormalSide string `json:"normal_side" jsonschema:"debit or credit: the side that increases this account"`
}

type listAccountsOut struct {
	Accounts []accountInfo `json:"accounts"`
}

func listAccounts(ctx context.Context, _ *mcp.CallToolRequest, _ listAccountsIn) (*mcp.CallToolResult, listAccountsOut, error) {
	s, err := getSession(ctx)
	if err != nil {
		return nil, listAccountsOut{}, err
	}
	accounts, err := db.GetAccountsByUserID(ctx, s.UserID)
	if err != nil {
		logger.Printf("list accounts: %v", err)
		return nil, listAccountsOut{}, errors.New("failed to load accounts")
	}

	// Deliberately copy only non-sensitive fields; balances never leave this process.
	out := listAccountsOut{Accounts: []accountInfo{}}
	for _, a := range accounts {
		out.Accounts = append(out.Accounts, accountInfo{
			ID: a.ID, Name: a.Name, Type: a.AccountType, NormalSide: a.DebitOrCredit,
		})
	}
	return nil, out, nil
}

type addTransactionIn struct {
	DebitAccountID  int    `json:"debit_account_id" jsonschema:"id of the account to debit, from list_accounts"`
	CreditAccountID int    `json:"credit_account_id" jsonschema:"id of the account to credit, from list_accounts"`
	Date            string `json:"date" jsonschema:"transaction date, YYYY-MM-DD"`
	Amount          string `json:"amount" jsonschema:"positive decimal amount with at most 2 decimal places, e.g. 12.50"`
	Description     string `json:"description" jsonschema:"short description of the transaction"`
}

type addTransactionOut struct {
	TransactionID int `json:"transaction_id"`
}

func addTransaction(ctx context.Context, _ *mcp.CallToolRequest, in addTransactionIn) (*mcp.CallToolResult, addTransactionOut, error) {
	s, err := getSession(ctx)
	if err != nil {
		return nil, addTransactionOut{}, err
	}
	id, err := ledger.AddTransaction(ctx, s.UserID, s.DEK, ledger.NewTransaction{
		DebitAccountID:  in.DebitAccountID,
		CreditAccountID: in.CreditAccountID,
		Date:            in.Date,
		Amount:          in.Amount,
		Description:     in.Description,
	})
	if ledger.IsValidationError(err) {
		return nil, addTransactionOut{}, err
	}
	if err != nil {
		logger.Printf("add transaction: %v", err)
		return nil, addTransactionOut{}, errors.New("failed to save transaction; nothing was written")
	}
	return nil, addTransactionOut{TransactionID: id}, nil
}

func main() {
	server := mcp.NewServer(&mcp.Implementation{Name: "accounting", Version: "0.1.0"}, &mcp.ServerOptions{
		Instructions: "Records double-entry transactions in the user's accounting app. " +
			"There is intentionally no way to read balances or past transactions. " +
			"Call list_accounts first to get account ids, then add_transaction.",
	})

	no := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_accounts",
		Description: "List the user's accounts (id, name, type, normal side). Balances are not available.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &no},
	}, listAccounts)
	mcp.AddTool(server, &mcp.Tool{
		Name: "add_transaction",
		Description: "Record one double-entry transaction: debit one account and credit another for the same amount. " +
			"The transaction and both balance updates are written atomically.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no},
	}, addTransaction)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		logger.Fatalf("server: %v", err)
	}
}

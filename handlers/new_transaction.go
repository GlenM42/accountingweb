package handlers

import (
	"encoding/base64"
	"html/template"
	"log"
	"net/http"
	"strconv"

	"accountingweb/db"
	"accountingweb/ledger"
	appmiddleware "accountingweb/middleware"
)

var newTransactionTmpl = template.Must(template.ParseFiles("templates/base.html", "templates/new_transaction.html"))

type newTransactionPageData struct {
	Username string
	Accounts []accountOption
	Error    string
}

type accountOption struct {
	ID   int
	Name string
}

func NewTransactionGet(w http.ResponseWriter, r *http.Request) {
	userID := appmiddleware.GetUserID(r)

	accounts, err := db.GetAccountsByUserID(r.Context(), userID)
	if err != nil {
		log.Printf("new transaction: fetch accounts: %v", err)
		http.Error(w, "Failed to load accounts", http.StatusInternalServerError)
		return
	}

	var options []accountOption
	for _, a := range accounts {
		options = append(options, accountOption{ID: a.ID, Name: a.Name})
	}

	newTransactionTmpl.ExecuteTemplate(w, "base", newTransactionPageData{
		Username: appmiddleware.GetUsername(r),
		Accounts: options,
	})
}

func NewTransactionPost(w http.ResponseWriter, r *http.Request) {
	userID := appmiddleware.GetUserID(r)
	dekB64 := appmiddleware.GetDEK(r)

	dek, err := base64.StdEncoding.DecodeString(dekB64)
	if err != nil {
		log.Printf("new transaction: decode dek: %v", err)
		http.Error(w, "Session error", http.StatusInternalServerError)
		return
	}

	debitID, err := strconv.Atoi(r.FormValue("debit_account_id"))
	if err != nil {
		renderNewTransactionError(w, r, userID, "Invalid debit account.")
		return
	}
	creditID, err := strconv.Atoi(r.FormValue("credit_account_id"))
	if err != nil {
		renderNewTransactionError(w, r, userID, "Invalid credit account.")
		return
	}

	_, err = ledger.AddTransaction(r.Context(), userID, dek, ledger.NewTransaction{
		DebitAccountID:  debitID,
		CreditAccountID: creditID,
		Date:            r.FormValue("transaction_date"),
		Amount:          r.FormValue("amount"),
		Description:     r.FormValue("description"),
	})
	if ledger.IsValidationError(err) {
		renderNewTransactionError(w, r, userID, err.Error())
		return
	}
	if err != nil {
		log.Printf("new transaction: %v", err)
		http.Error(w, "Failed to save transaction", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/transaction_history", http.StatusSeeOther)
}

func renderNewTransactionError(w http.ResponseWriter, r *http.Request, userID int, msg string) {
	accounts, err := db.GetAccountsByUserID(r.Context(), userID)
	if err != nil {
		log.Printf("new transaction: fetch accounts for error page: %v", err)
		http.Error(w, "Failed to load accounts", http.StatusInternalServerError)
		return
	}

	var options []accountOption
	for _, a := range accounts {
		options = append(options, accountOption{ID: a.ID, Name: a.Name})
	}

	w.WriteHeader(http.StatusUnprocessableEntity)
	newTransactionTmpl.ExecuteTemplate(w, "base", newTransactionPageData{
		Username: appmiddleware.GetUsername(r),
		Accounts: options,
		Error:    msg,
	})
}

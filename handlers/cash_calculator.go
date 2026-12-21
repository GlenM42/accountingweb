package handlers

import (
	"html/template"
	"net/http"

	appmiddleware "accountingweb/middleware"
)

var cashCalculatorTmpl = template.Must(template.ParseFiles("templates/base.html", "templates/cash_calculator.html"))

type cashCalculatorPageData struct {
	Username string
}

// CashCalculatorGet renders the cash calculator. All calculation happens in
// the browser; the page never sends the entered counts to the server.
func CashCalculatorGet(w http.ResponseWriter, r *http.Request) {
	cashCalculatorTmpl.ExecuteTemplate(w, "base", cashCalculatorPageData{
		Username: appmiddleware.GetUsername(r),
	})
}

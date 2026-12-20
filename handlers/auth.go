package handlers

import (
	"encoding/base64"
	"html/template"
	"log"
	"net/http"

	"accountingweb/auth"
	appmiddleware "accountingweb/middleware"
)

var tmpl = template.Must(template.ParseFiles("templates/login.html"))

type loginPageData struct {
	Error string
}

func LoginGet(w http.ResponseWriter, r *http.Request) {
	tmpl.Execute(w, loginPageData{})
}

func LoginPost(w http.ResponseWriter, r *http.Request) {
	username := r.FormValue("username")
	password := r.FormValue("password")

	// 1. Verify credentials and unwrap the DEK
	sess, err := auth.Login(r.Context(), username, password)
	if err != nil {
		tmpl.Execute(w, loginPageData{Error: "Invalid credentials"})
		return
	}

	// 2. Store user info and DEK in session
	session, err := appmiddleware.GetSession(r)
	if err != nil {
		log.Printf("get session error: %v", err)
		tmpl.Execute(w, loginPageData{Error: "Session error"})
		return
	}

	session.Values[appmiddleware.SessionKeyUserID] = sess.UserID
	session.Values[appmiddleware.SessionKeyUsername] = sess.Username
	session.Values[appmiddleware.SessionKeyDEK] = base64.StdEncoding.EncodeToString(sess.DEK)

	if err := session.Save(r, w); err != nil {
		log.Printf("session save error: %v", err)
		tmpl.Execute(w, loginPageData{Error: "Session error"})
		return
	}

	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func LogoutPost(w http.ResponseWriter, r *http.Request) {
	session, err := appmiddleware.GetSession(r)
	if err == nil {
		session.Options.MaxAge = -1
		session.Save(r, w)
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package secretname tells from the name of a variable, a field or a column whether it holds a password or
// a key.
package secretname

import (
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/masking"
)

// Class says what a name promises about the value beside it.
type Class int

const (
	Plain  Class = iota
	SignIn       // "auth", "cookie", "creds": holds a sign-in when its value is written out
	Secret       // "password", "db_pass", "apiKey"
)

var (
	camel     = regexp.MustCompile(`([\p{Ll}\d])(\p{Lu})`)
	nameParts = regexp.MustCompile(`[\pL\pN]+`)

	// The word for a password in the languages scripts are often written in.
	secretWords = strings.Fields(`pass password passwd passwort passphrase passcode passw pwd pw pswd psw pin
		secret secrets token apikey passkey parola parolă parole mdp motdepasse kennwort contrasena contraseña clave
		senha wachtwoord haslo hasło lozinka heslo jelszo salasana losenord lösenord adgangskode sifre şifre`)
	secretEnds = strings.Fields(`password passwd passwort passphrase secret token apikey pwd pass kennwort parola parolă`)
	keyBefore  = strings.Fields(`api access account auth client encryption private secret shared signing subscription master license app consumer`)
	signIns    = strings.Fields(`auth authorization cookie cookies cred creds credential credentials key session sessionid sig signature`)
	// Words with "pass" in them that have nothing to do with a password.
	notSecret = strings.Fields(`passport passports passenger passengers passage passed bypass compass surpass`)
	// What a name ends in when it tells something about a secret and is not the secret.
	aboutSecret = strings.Fields(`length len policy field file files path dir expires expired expiry expiration days age
		enabled changed set lastset reset timeout url uri endpoint name names format prompt column count size type
		thru through logon login required valid ok error hash label hint rules min max time date locked prefix algorithm index id ids iterator`)
)

// ClassOf says what the name promises. One that tells something about a password, such as
// password_expires, is plain.
func ClassOf(name string) Class {
	parts := nameParts.FindAllString(strings.ToLower(camel.ReplaceAllString(name, "${1}_$2")), -1)
	for len(parts) > 1 && len(strings.TrimLeft(parts[len(parts)-1], "0123456789")) == 0 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return Plain
	}
	last := parts[len(parts)-1]
	if len(parts) > 1 && slices.Contains(aboutSecret, last) {
		return Plain
	}
	for i, p := range parts {
		p = strings.TrimRight(p, "0123456789")
		if slices.Contains(secretWords, p) {
			return Secret
		}
		for _, end := range secretEnds {
			if strings.HasSuffix(p, end) && p != "bypass" && p != "compass" && p != "surpass" {
				return Secret
			}
		}
		if p == "key" && i > 0 && slices.Contains(keyBefore, parts[i-1]) {
			return Secret
		}
	}
	if slices.Contains(signIns, last) {
		return SignIn
	}
	return Plain
}

// OfSecret says that the name promises a password or a key itself, and not something about it, such as
// when it expires.
func OfSecret(name string) bool {
	parts := nameParts.FindAllString(strings.ToLower(camel.ReplaceAllString(name, "${1}_$2")), -1)
	for len(parts) > 1 && slices.Contains([]string{"at", "on", "utc"}, parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 || len(parts) > 1 && slices.Contains(aboutSecret, parts[len(parts)-1]) {
		return false
	}
	if ClassOf(strings.Join(parts, "_")) == Secret {
		return true
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return slices.Contains(notSecret, p) })
	return masking.SecretShaped(strings.Join(parts, "_"))
}

// KindOf is "key" for what a program signs in with and "password" for the rest.
func KindOf(name string) string {
	name = strings.ToLower(name)
	for _, w := range []string{"key", "token", "bearer", "basic", "authorization", "cookie", "session", "sig"} {
		if strings.Contains(name, w) {
			return "key"
		}
	}
	return "password"
}

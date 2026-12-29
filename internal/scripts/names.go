// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"regexp"
	"slices"
	"strings"
)

// nameClass says what a name in a script promises about the value beside it.
type nameClass int

const (
	plainName  nameClass = iota
	signInName           // "auth", "cookie", "creds": holds a sign-in when its value is written out
	secretName           // "password", "db_pass", "apiKey"
)

var (
	camel     = regexp.MustCompile(`([\p{Ll}\d])(\p{Lu})`)
	nameParts = regexp.MustCompile(`[\pL\pN]+`)

	// The word for a password in the languages scripts are often written in.
	secretWords = strings.Fields(`pass password passwd passwort passphrase passcode passw pwd pw pswd psw pin
		secret secrets token apikey passkey parola parole mdp motdepasse kennwort contrasena contraseña clave
		senha wachtwoord haslo hasło lozinka heslo jelszo salasana losenord lösenord adgangskode sifre şifre`)
	secretEnds = strings.Fields(`password passwd passwort passphrase secret token apikey pwd pass kennwort parola`)
	keyBefore  = strings.Fields(`api access account auth client encryption private secret shared signing subscription master license app consumer`)
	signIns    = strings.Fields(`auth authorization cookie cookies cred creds credential credentials key session sessionid sig signature`)
	// What a name ends in when it tells something about a secret and is not the secret.
	aboutSecret = strings.Fields(`length len policy field file files path dir expires expired expiry expiration days age
		enabled changed set lastset reset timeout url uri endpoint name names format prompt column count size type
		thru through logon login required valid ok error hash label hint rules min max time date locked prefix algorithm index id ids iterator`)
)

func classOf(name string) nameClass {
	parts := nameParts.FindAllString(strings.ToLower(camel.ReplaceAllString(name, "${1}_$2")), -1)
	for len(parts) > 1 && len(strings.TrimLeft(parts[len(parts)-1], "0123456789")) == 0 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return plainName
	}
	last := parts[len(parts)-1]
	if len(parts) > 1 && slices.Contains(aboutSecret, last) {
		return plainName
	}
	for i, p := range parts {
		p = strings.TrimRight(p, "0123456789")
		if slices.Contains(secretWords, p) {
			return secretName
		}
		for _, end := range secretEnds {
			if strings.HasSuffix(p, end) && p != "bypass" && p != "compass" && p != "surpass" {
				return secretName
			}
		}
		if p == "key" && i > 0 && slices.Contains(keyBefore, parts[i-1]) {
			return secretName
		}
	}
	if slices.Contains(signIns, last) {
		return signInName
	}
	return plainName
}

// kindOf is "key" for what a program signs in with and "password" for the rest.
func kindOf(name string) string {
	name = strings.ToLower(name)
	for _, w := range []string{"key", "token", "bearer", "basic", "authorization", "cookie", "session", "sig"} {
		if strings.Contains(name, w) {
			return "key"
		}
	}
	return "password"
}

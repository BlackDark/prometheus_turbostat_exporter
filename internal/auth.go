package internal

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

func BasicAuth(next http.HandlerFunc, basicAuthUsername, basicAuthPassword string) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ok is false when the Authorization header is absent or malformed.
		username, password, ok := r.BasicAuth()
		if ok {
			usernameHash := sha256.Sum256([]byte(username))
			passwordHash := sha256.Sum256([]byte(password))
			expectedUsernameHash := sha256.Sum256([]byte(basicAuthUsername))
			expectedPasswordHash := sha256.Sum256([]byte(basicAuthPassword))

			// Compare in constant time and evaluate both checks before branching,
			// so the response does not reveal which credential was wrong.
			usernameMatch := (subtle.ConstantTimeCompare(usernameHash[:], expectedUsernameHash[:]) == 1)
			passwordMatch := (subtle.ConstantTimeCompare(passwordHash[:], expectedPasswordHash[:]) == 1)

			if usernameMatch && passwordMatch {
				next.ServeHTTP(w, r)
				return
			}
		}

		// Missing, malformed and wrong credentials all get the same 401 challenge.
		w.Header().Set("WWW-Authenticate", `Basic realm="restricted", charset="UTF-8"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	})
}

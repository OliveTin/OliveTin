package api

import (
	"errors"
	"net/http"
	"strconv"

	"connectrpc.com/connect"
)

// MaxRequestBodyBytes is the largest API request body that is accepted, both
// as sent and after any Content-Encoding (such as gzip) is decompressed. No
// API call needs anywhere near this much.
const MaxRequestBodyBytes = 4 << 20

// maxLoginUsernameBytes is the longest username a login request may carry.
// Longer usernames are refused before any password hashing or logging.
const maxLoginUsernameBytes = 256

// maxLoggedUsernameRunes is how much of a client-supplied username is written
// to the log.
const maxLoggedUsernameRunes = 64

var errUsernameTooLong = errors.New("username is too long")

// limitRequestBody caps the size of the request body as it is read off the
// wire. connect.WithReadMaxBytes caps the decompressed size separately.
func limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
		next.ServeHTTP(w, r)
	})
}

func checkLoginUsernameLength(username string) error {
	if len(username) > maxLoginUsernameBytes {
		return connect.NewError(connect.CodeInvalidArgument, errUsernameTooLong)
	}

	return nil
}

// usernameForLog returns a client-supplied username that is safe to log: cut
// to maxLoggedUsernameRunes, with control and non-printable characters escaped
// so that it cannot add lines or fields to the log.
func usernameForLog(username string) string {
	runes := []rune(username)
	suffix := ""

	if len(runes) > maxLoggedUsernameRunes {
		runes = runes[:maxLoggedUsernameRunes]
		suffix = "..."
	}

	quoted := strconv.Quote(string(runes))

	return quoted[1:len(quoted)-1] + suffix
}

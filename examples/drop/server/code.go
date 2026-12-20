package main

import (
	"crypto/rand"
	"crypto/subtle"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// codeAlphabet leaves out look-alikes (0/o, 1/l/i) so a code read off one
// screen can be typed on another. Six of these give 31^6, about 887 million
// codes; the per-address lockout below keeps guessing impractical.
const codeAlphabet = "23456789abcdefghjkmnpqrstuvwxyz"

const (
	codeLen   = 6
	maxFails  = 10               // wrong codes from one address before it is locked out
	lockFor   = 10 * time.Minute // how long a lockout (and a failure count) lasts
	minCodeLn = 6
)

func newCode() string {
	b := make([]byte, codeLen)
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b)
}

// sameCode compares case-insensitively (a phone keyboard capitalizes the
// first letter) and in constant time.
func sameCode(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(strings.ToLower(want))) == 1
}

// limiter counts wrong codes per client address.
type limiter struct {
	mu    sync.Mutex
	fails map[string]*failCount
	now   func() time.Time
}

type failCount struct {
	n     int
	first time.Time
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (l *limiter) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

// locked reports whether ip has used up its wrong guesses.
func (l *limiter) locked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.fails[ip]
	if f == nil {
		return false
	}
	if l.clock().Sub(f.first) > lockFor {
		delete(l.fails, ip)
		return false
	}
	return f.n >= maxFails
}

func (l *limiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fails == nil {
		l.fails = map[string]*failCount{}
	}
	f := l.fails[ip]
	if f == nil || l.clock().Sub(f.first) > lockFor {
		f = &failCount{first: l.clock()}
		l.fails[ip] = f
	}
	f.n++
}

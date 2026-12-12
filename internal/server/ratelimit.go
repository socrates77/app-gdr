package server

import "time"

// Limiti predefiniti dei messaggi da un client. Una partita a turni ne
// manda pochi al secondo (intent, ping): il limite ferma solo i client
// guasti o ostili.
const (
	DefaultRateLimit = 20 // messaggi al secondo, in media
	DefaultRateBurst = 40 // messaggi di fila oltre la media
)

// bucket è un secchio di gettoni: si riempie di rate gettoni al secondo
// fino a burst, e ogni messaggio ne consuma uno. Lo usa una sola goroutine
// (il readLoop della connessione).
type bucket struct {
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newBucket(rate, burst int, now time.Time) *bucket {
	return &bucket{rate: float64(rate), burst: float64(burst), tokens: float64(burst), last: now}
}

// allow dice se un messaggio arrivato in now rientra nel limite.
func (b *bucket) allow(now time.Time) bool {
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = min(b.burst, b.tokens+dt*b.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

package auth

import (
	"sync"
	"time"
)

type IPRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func NewIPRateLimiter() *IPRateLimiter {
	return &IPRateLimiter{
		buckets: make(map[string][]time.Time),
	}
}

func (l *IPRateLimiter) Allow(bucket, ip string, limit int, window time.Duration) bool {
	if limit <= 0 || window <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-window)
	key := bucket + "|" + ip

	l.mu.Lock()
	defer l.mu.Unlock()
	prev := l.buckets[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		l.buckets[key] = kept
		return false
	}
	kept = append(kept, now)
	l.buckets[key] = kept
	return true
}

package auth

import (
	"sync"
	"time"
)

type IPRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
	ops     uint64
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
	l.ops++
	if l.ops%256 == 0 || len(l.buckets) > 2048 {
		staleCutoff := now.Add(-max(window, 15*time.Minute))
		for k, tsList := range l.buckets {
			if len(tsList) == 0 || !tsList[len(tsList)-1].After(staleCutoff) {
				delete(l.buckets, k)
			}
		}
	}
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

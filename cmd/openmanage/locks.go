package main

import "sync"

// keyedMutex serialises the guest key file per device so two creates or an expiry cannot race.
type keyedMutex struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

func (k *keyedMutex) lock(id string) func() {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*sync.Mutex{}
	}
	mu := k.m[id]
	if mu == nil {
		mu = &sync.Mutex{}
		k.m[id] = mu
	}
	k.mu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// tryLock is lock without waiting. It reports false when another caller already holds the
// key, which lets a request refuse politely instead of blocking.
func (k *keyedMutex) tryLock(id string) (func(), bool) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*sync.Mutex{}
	}
	mu := k.m[id]
	if mu == nil {
		mu = &sync.Mutex{}
		k.m[id] = mu
	}
	k.mu.Unlock()
	if !mu.TryLock() {
		return nil, false
	}
	return mu.Unlock, true
}

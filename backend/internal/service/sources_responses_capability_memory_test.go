//go:build unit

package service

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestResponsesCapabilityMemoryIsolation(t *testing.T) {
	var memory, other responsesCapabilityMemory
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	const model, protocol = "mapped", "responses"
	require.False(t, memory.active())
	memory.remember(nil, model, protocol, capVideoRead)
	memory.remember(account, model, protocol, capVideoRead|capClock)
	memory.remember(account, "", protocol, capAudioInput)
	memory.remember(account, model, "", capClock)
	require.Zero(t, testing.AllocsPerRun(10, func() {
		memory.remember(account, model, protocol, 0)
		memory.lookup(account, model, protocol, 0)
	}))
	require.Nil(t, memory.entries)
	memory.remember(account, model, protocol, capVideoRead)
	require.True(t, memory.active())
	require.Equal(t, capVideoRead, memory.lookup(account, model, protocol, capVideoRead|capAudioInput))
	require.Zero(t, memory.lookup(account, model, protocol, capClock|capAudioInput|capCacheOptions|capCacheBreakpoint))
	require.Zero(t, memory.lookup(account, model, protocol, 0))
	require.Zero(t, other.lookup(account, model, protocol, capVideoRead))
	require.Zero(t, memory.lookup(account, "different", protocol, capVideoRead))
	require.Zero(t, memory.lookup(account, model, "websocket", capVideoRead))

	// Usage metadata changes on an otherwise unchanged provider route.
	account.UpdatedAt = time.Now()
	require.Equal(t, capVideoRead, memory.lookup(account, model, protocol, capVideoRead))
	proxy := int64(2)
	for _, change := range []func(*Account){
		func(a *Account) { a.ID++ },
		func(a *Account) { a.Type = AccountTypeOAuth },
		func(a *Account) { a.ProxyID = &proxy },
		func(a *Account) { a.Credentials = map[string]any{"base_url": "fixture"} },
		func(a *Account) { a.Credentials = map[string]any{"api_key": "fixture"} },
		func(a *Account) { a.Extra = map[string]any{"openai_passthrough": true} },
		func(a *Account) {
			a.Credentials = map[string]any{credKeyHeaderOverrideEnabled: true, credKeyHeaderOverrides: map[string]any{"x-route": "test"}}
		},
		func(a *Account) {
			a.Credentials = map[string]any{credKeyHeaderOverrideEnabled: true, credKeyHeaderOverrides: map[string]string{"x-route": "test"}}
		},
	} {
		updated := *account
		change(&updated)
		require.Zero(t, memory.lookup(&updated, model, protocol, capVideoRead))
	}
}

func TestResponsesCapabilityMemoryExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var m responsesCapabilityMemory
		a := &Account{ID: 1}
		m.remember(a, "model", "responses", capCacheOptions)
		<-time.After(time.Minute)
		m.remember(a, "model", "responses", capCacheBreakpoint)
		<-time.After(4*time.Minute - time.Nanosecond)
		require.Equal(t, capCacheOptions, m.lookup(a, "model", "responses", capCacheOptions))
		<-time.After(time.Nanosecond)
		require.Zero(t, m.lookup(a, "model", "responses", capCacheOptions))
		require.True(t, m.active())
		require.Equal(t, capCacheBreakpoint, m.lookup(a, "model", "responses", capCacheOptions|capCacheBreakpoint))
		<-time.After(time.Minute)
		require.False(t, m.active())
		require.Zero(t, m.lookup(a, "model", "responses", capCacheBreakpoint))
	})
}

func TestResponsesCapabilityMemoryBounded(t *testing.T) {
	var m responsesCapabilityMemory
	remember := func(id int64) { m.remember(&Account{ID: id}, "model", "responses", capClock) }
	for id := int64(1); id <= responsesCapabilityLimit; id++ {
		remember(id)
	}
	remember(1)
	remember(responsesCapabilityLimit + 1)
	require.Len(t, m.entries, responsesCapabilityLimit)
	require.Equal(t, responsesCapabilityLimit, m.order.Len())
	require.Equal(t, capClock, m.lookup(&Account{ID: 1}, "model", "responses", capClock))
	require.Zero(t, m.lookup(&Account{ID: 2}, "model", "responses", capClock))
}

func TestResponsesCapabilityMemoryConcurrent(t *testing.T) {
	var m responsesCapabilityMemory
	var wg sync.WaitGroup
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	for _, bit := range []responsesCapability{capClock, capVideoRead, capCacheOptions, capCacheBreakpoint} {
		wg.Go(func() {
			for range 100 {
				m.remember(a, "model", "responses", bit)
				if !m.active() || m.lookup(a, "model", "responses", bit|capAudioInput) != bit {
					t.Error("unrelated capability changed the lookup result")
					return
				}
			}
		})
	}
	wg.Wait()
	require.Len(t, m.entries, 4)
	require.Zero(t, m.lookup(a, "model", "responses", capAudioInput))
}

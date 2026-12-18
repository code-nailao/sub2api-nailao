package openaivideo

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSourcesFilesExpiryDuringRead(t *testing.T) {
	s := NewStore()
	defer s.Stop()
	clock := withClock(s)
	owner, valid := alice.owner()
	mp4 := mp4Fixtures(t)["faststart"]
	id := uploadOK(t, s, alice, mp4)

	clock.add(DefaultTTL - time.Nanosecond)
	data, release, ok := s.Acquire(owner, valid, id)
	require.True(t, ok)
	require.Equal(t, mp4, data)
	held := usedBytes(s)
	require.Positive(t, held)

	// Acquiring the file must not extend its lifetime.
	clock.add(time.Nanosecond)
	_, _, ok = s.Acquire(owner, valid, id)
	require.False(t, ok)
	require.False(t, s.HasFile(owner, valid, id))
	expectError(t, doDelete(s, alice, id), http.StatusNotFound, "file_not_found")
	require.Equal(t, held, usedBytes(s))
	release()
	require.Zero(t, usedBytes(s))

	// Delete must also honor expiry without a preceding lookup or timer sweep.
	id = uploadOK(t, s, alice, mp4)
	clock.add(DefaultTTL)
	expectError(t, doDelete(s, alice, id), http.StatusNotFound, "file_not_found")
	require.Zero(t, usedBytes(s))
}

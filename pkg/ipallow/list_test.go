package ipallow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListEmptyAllowsAll(t *testing.T) {
	l, err := New(nil)
	require.NoError(t, err)
	assert.False(t, l.Enabled())
	assert.True(t, l.HostAllowed("203.0.113.1:1234"))
}

func TestListSingleIP(t *testing.T) {
	l, err := New([]string{"127.0.0.1", "::1"})
	require.NoError(t, err)
	assert.True(t, l.HostAllowed("127.0.0.1:8080"))
	assert.True(t, l.HostAllowed("[::1]:8081"))
	assert.False(t, l.HostAllowed("10.0.0.1:8080"))
}

func TestListCIDR(t *testing.T) {
	l, err := New([]string{"192.168.0.0/16"})
	require.NoError(t, err)
	assert.True(t, l.HostAllowed("192.168.1.50:9000"))
	assert.False(t, l.HostAllowed("10.0.0.1:9000"))
}

func TestListInvalidEntry(t *testing.T) {
	_, err := New([]string{"not-an-ip"})
	require.Error(t, err)
	_, err = New([]string{"10.0.0.0/33"})
	require.Error(t, err)
}

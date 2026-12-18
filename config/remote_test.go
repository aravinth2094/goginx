package config

import "testing"

func TestRemoteClientHasTimeout(t *testing.T) {
	if remoteClient.Timeout == 0 {
		t.Error("remote config client has no timeout")
	}
}

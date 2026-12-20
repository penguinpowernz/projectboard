package main

import (
	"errors"
	"testing"
	"time"
)

func TestRemoteStatusText(t *testing.T) {
	for _, c := range []struct {
		name    string
		enabled bool
		url     string
		err     error
		want    string
		isErr   bool
	}{
		{"off", false, "", nil, "Off", false},
		{"enabled but not listening", true, "", nil, "Off", false},
		{"listening", true, "https://127.0.0.1:8765", nil, "Listening on https://127.0.0.1:8765", false},
		{"error wins", true, "", errors.New("address in use"), "address in use", true},
	} {
		got, isErr := remoteStatusText(c.enabled, c.url, c.err)
		if got != c.want || isErr != c.isErr {
			t.Errorf("%s: got %q,%v want %q,%v", c.name, got, isErr, c.want, c.isErr)
		}
	}
}

func TestRemoteDeviceInfoAndRevoke(t *testing.T) {
	b := &Board{}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{
		{ID: "a", Name: "Pixel", PairedAt: time.Now()},
		{ID: "b", Name: "Old", PairedAt: time.Now()},
	}
	if got := remoteDeviceInfo(b.remoteDevices()[0]); got == "" {
		t.Error("empty info")
	}
	if !b.revokeRemoteDevice("a") || b.revokeRemoteDevice("a") {
		t.Error("revoke should succeed once")
	}
	if ds := b.remoteDevices(); len(ds) != 1 || ds[0].ID != "b" {
		t.Errorf("devices after revoke: %+v", ds)
	}
}

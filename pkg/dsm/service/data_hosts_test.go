// Copyright 2026 Synology Inc.

package service

import (
	"reflect"
	"testing"
)

func TestNormalizeDataHosts(t *testing.T) {
	got, err := normalizeDataHosts([]string{" 10.0.1.1 ", "", "10.0.2.1", "10.0.1.1", "  ", "data.example.com"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"10.0.1.1", "10.0.2.1", "data.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("normalizeDataHosts = %v, want %v", got, want)
	}

	// Unset must stay empty, that is what keeps the old behaviour.
	if got, err := normalizeDataHosts(nil); err != nil || len(got) != 0 {
		t.Errorf("normalizeDataHosts(nil) = %v, %v, want empty", got, err)
	}
}

// A port would end up as "10.0.1.1:3260:3260". Dropping the entry instead
// would send the data back to the management address without a word, which is
// the very thing dataHosts is set to avoid.
func TestMalformedDataHostsAreRejected(t *testing.T) {
	for _, host := range []string{"10.0.1.1:3260", "iscsi://10.0.1.1", "fe80::1", "10.0.1.1 10.0.2.1", "10.0.1", "999.1.1.1"} {
		if got, err := normalizeDataHosts([]string{"10.0.9.9", host}); err == nil {
			t.Errorf("normalizeDataHosts(%q) = %v, want an error", host, got)
		}
	}
}

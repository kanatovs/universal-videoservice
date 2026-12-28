package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpDoesNotRequireDatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Usage:") || stderr.Len() != 0 {
		t.Fatal("help did not return usage without database access")
	}
}

func TestInvalidArgumentsAreNotEchoed(t *testing.T) {
	for _, args := range [][]string{
		{"private-argument"},
		{"key", "create", "--unknown=private-argument"},
		{"project", "create", "--name", "Demo", "private-argument"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || strings.Contains(stderr.String(), "private-argument") {
			t.Fatal("invalid command exposed its arguments or returned the wrong status")
		}
	}
}

func TestMeetingOpenRejectsInvalidURLBeforeStorage(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://video@127.0.0.1:1/video")
	var stdout, stderr bytes.Buffer
	code := run([]string{"meeting", "open", "--url", "ftp://private-argument"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "public URL") || strings.Contains(stderr.String(), "private-argument") {
		t.Fatal("invalid URL was accepted or echoed")
	}
}

func TestAdministrativeCommandRequiresDatabaseConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"project", "create", "--name", "Demo"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "DATABASE_URL") {
		t.Fatal("missing database configuration was not reported safely")
	}
}

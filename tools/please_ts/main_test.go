package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintUsage(t *testing.T) {
	var buf bytes.Buffer
	printUsage(&buf)
	output := buf.String()
	for _, want := range []string{"please_ts", "compile", "bundle", "binary", "dev", "testrunner", "unpack"} {
		if !strings.Contains(output, want) {
			t.Errorf("expected %q in usage:\n%s", want, output)
		}
	}
}

func TestRunCommand(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{name: "help flag succeeds", args: []string{"--help"}, wantErr: false},
		{name: "unknown subcommand fails", args: []string{"invalid_subcommand"}, wantErr: true},
		{name: "empty args fails", args: nil, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := runCommand(tc.args)
			got := err != nil
			if got != tc.wantErr {
				t.Errorf("runCommand(%v) err=%v, wantErr=%v", tc.args, err, tc.wantErr)
			}
		})
	}
}

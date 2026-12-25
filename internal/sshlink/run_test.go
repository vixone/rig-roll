package sshlink

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunRunsACommandOnARealSSHServer(t *testing.T) {
	s := startSSHD(t)
	ctx := context.Background()
	d := Dest{Host: "lab", KeyFile: s.file("key")}

	if err := s.client.Run(ctx, d, "", "true", nil, nil); part(err) != Unknown {
		t.Fatal("a server it does not know:", err)
	}
	_, known, err := s.client.Fingerprint(ctx, d)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := s.client.Run(ctx, d, known, "tr a-z A-Z; echo done", strings.NewReader("in\n"), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "IN\ndone\n" {
		t.Fatalf("out %q", out.String())
	}

	// The command's own failure is not ssh's: it carries what it said.
	var re *RemoteError
	err = s.client.Run(ctx, d, known, "echo no room >&2; exit 3", nil, nil)
	if !errors.As(err, &re) || re.Code != 3 || !strings.Contains(err.Error(), "no room") {
		t.Fatal(err)
	}

	wrong := d
	wrong.User = "nobody-here"
	if err := s.client.Run(ctx, wrong, known, "true", nil, nil); part(err) != SignIn {
		t.Fatal(err)
	}

	short, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	start := time.Now()
	if err := s.client.Run(short, d, known, "sleep 30", nil, nil); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
		t.Fatal(err, time.Since(start))
	}
}

package app

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

func TestApplySampleNeedsConfirmationOnSameNetwork(t *testing.T) {
	now := time.Date(2025, 1, 1, 9, 0, 0, 0, time.UTC)
	state := NetworkState{Mode: core.NetworkOffice, ModeFingerprint: "fp"}
	home := networkSample{Mode: core.NetworkHome, Fingerprint: "fp", Detail: "direct"}

	if applySample(&state, home, now, false) || state.Mode != core.NetworkOffice || state.Candidate != core.NetworkHome {
		t.Fatalf("first sample switched at once: %+v", state)
	}
	if applySample(&state, home, now.Add(5*time.Second), false) || state.Mode != core.NetworkOffice {
		t.Fatalf("second sample within %s switched: %+v", networkConfirmAfter, state)
	}
	if !applySample(&state, home, now.Add(networkConfirmAfter), false) || state.Mode != core.NetworkHome || state.Candidate != "" {
		t.Fatalf("confirmed sample did not switch: %+v", state)
	}

	// A candidate older than the TTL starts over instead of confirming.
	state = NetworkState{Mode: core.NetworkOffice, ModeFingerprint: "fp"}
	applySample(&state, home, now, false)
	if applySample(&state, home, now.Add(networkCandidateTTL+time.Second), false) || state.CandidateAt != now.Add(networkCandidateTTL+time.Second) {
		t.Fatalf("expired candidate confirmed: %+v", state)
	}

	// A sample agreeing with the mode clears the candidate.
	applySample(&state, networkSample{Mode: core.NetworkOffice, Fingerprint: "fp"}, now.Add(time.Hour), false)
	if state.Candidate != "" {
		t.Fatalf("candidate kept after an agreeing sample: %+v", state)
	}
}

func TestApplySampleSwitchesAtOnceOnANewNetwork(t *testing.T) {
	now := time.Now()
	state := NetworkState{Mode: core.NetworkOffice, ModeFingerprint: "office-lan"}
	if !applySample(&state, networkSample{Mode: core.NetworkHome, Fingerprint: "home-wifi"}, now, false) || state.Mode != core.NetworkHome {
		t.Fatalf("new network did not switch at once: %+v", state)
	}
	// "unknown" blocks all traffic, so it always needs confirmation.
	state = NetworkState{Mode: core.NetworkHome, ModeFingerprint: "home-wifi"}
	if applySample(&state, networkSample{Mode: core.NetworkUnknown, Fingerprint: "other"}, now, false) || state.Mode != core.NetworkHome {
		t.Fatalf("unknown accepted without confirmation: %+v", state)
	}
	// A forced (user) detection accepts the conclusive result immediately.
	state = NetworkState{Mode: core.NetworkOffice, ModeFingerprint: "fp"}
	if !applySample(&state, networkSample{Mode: core.NetworkHome, Fingerprint: "fp"}, now, true) || state.Mode != core.NetworkHome {
		t.Fatalf("forced detection did not switch: %+v", state)
	}
	// A fresh state takes the first conclusive sample.
	state = NetworkState{}
	if !applySample(&state, networkSample{Mode: core.NetworkHotel, Fingerprint: "fp"}, now, false) || state.Mode != core.NetworkHotel {
		t.Fatalf("first sample not accepted: %+v", state)
	}
}

func TestApplySampleKeepsModeWhenInconclusiveOrPinned(t *testing.T) {
	now := time.Now()
	state := NetworkState{Mode: core.NetworkOffice, ModeFingerprint: "fp", Candidate: core.NetworkHome, CandidateAt: now.Add(-time.Minute)}
	if applySample(&state, networkSample{Inconclusive: true, Detail: "no route"}, now, true) || state.Mode != core.NetworkOffice || !state.Inconclusive {
		t.Fatalf("inconclusive sample changed the mode: %+v", state)
	}
	if state.Candidate != core.NetworkHome {
		t.Fatal("inconclusive sample dropped the pending candidate")
	}
	state = NetworkState{Mode: core.NetworkHotel, Pinned: true}
	if applySample(&state, networkSample{Mode: core.NetworkHome, Fingerprint: "x"}, now, true) || state.Mode != core.NetworkHotel || state.Observed != core.NetworkHome {
		t.Fatalf("pinned mode changed: %+v", state)
	}
}

func TestClassifyNetwork(t *testing.T) {
	ok := probeOutcome{ProbeResult: ProbeResult{OK: true, Detail: "ok"}}
	failed := probeOutcome{err: errors.New("connection refused")}
	dnsFailed := probeOutcome{err: &net.DNSError{Err: "no such host", Name: "example.com"}}
	cases := []struct {
		name                     string
		env                      probeEnv
		upstream, direct, portal probeOutcome
		want                     core.NetworkMode
		inconclusive             bool
	}{
		{"proxy reachable", probeEnv{}, ok, failed, failed, core.NetworkOffice, false},
		{"proxy wins over a broken environment", probeEnv{problem: "x"}, ok, failed, failed, core.NetworkOffice, false},
		{"no default route", probeEnv{problem: "no route"}, failed, ok, failed, "", true},
		// A portal usually blocks HTTPS until login.
		{"portal with HTTPS blocked", probeEnv{}, failed, failed, ok, core.NetworkHotel, false},
		{"direct internet", probeEnv{}, failed, ok, probeOutcome{}, core.NetworkHome, false},
		{"link DNS silent", probeEnv{}, failed, dnsFailed, dnsFailed, "", true},
		{"nothing reachable", probeEnv{}, failed, failed, failed, core.NetworkUnknown, false},
	}
	for _, tc := range cases {
		sample := classifyNetwork(tc.env, tc.upstream, tc.direct, tc.portal)
		if sample.Inconclusive != tc.inconclusive || (!tc.inconclusive && sample.Mode != tc.want) {
			t.Errorf("%s: got %+v", tc.name, sample)
		}
	}
}

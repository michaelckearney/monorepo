package agent

import (
	"context"
	"github.com/michaelckearney/monorepo/projects/harness/internal/integrations"
)

type launch struct {
	Command, Env []string
	Provider     string
}

// The adapter gets the session's proxy key, never the provider credential.
// The host handles credential refresh, process execution and transcripts.
func plan(name string, s Session) launch {
	var p launch
	err := integrations.Call(context.Background(), name, "launch", struct {
		Session
		State, Output, Import string
	}{s, State, Output, opencodeImport}, &p)
	if err != nil {
		panic(err)
	}
	return p
}

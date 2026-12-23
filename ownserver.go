package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"

	"rigroll/internal/store"
)

// ownServer refuses a command that would stop or change the rig-roll that
// runs the member whose shell this is: that shell's RIGROLL_URL is its
// address. It stops mistakes, not a member that wants to get round it.
func ownServer(command string) error {
	u, err := url.Parse(os.Getenv("RIGROLL_URL"))
	if err != nil || u.Host == "" {
		return nil
	}
	// server.json is read directly: a server that does not answer now is
	// refused too.
	var si serverInfo
	if ok, _ := store.ReadJSON(infoPath(), &si); !ok || si.Addr != u.Host {
		return nil
	}
	const whose = "This shell belongs to a member of a team that this rig-roll runs, "
	if command == "stop" {
		return errors.New(whose + "so rig-roll did not stop it. Only the owner stops it, in their own terminal. " +
			"To stop a test server of your own, give the RIGROLL_HOME you started it with: RIGROLL_HOME=<folder> rig-roll stop")
	}
	return fmt.Errorf(whose+"so rig-roll %s changed nothing. Make or remove teams on the page, or ask your Lead. "+
		"To try the command, start a test server of your own with RIGROLL_HOME=<folder> rig-roll up --port 0, "+
		"then put the same RIGROLL_HOME=<folder> before the command.", command)
}

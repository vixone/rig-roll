package main

import "os"

// keptFolders are where a factory's folder may be in the Docker image: what
// is elsewhere in the container is lost with it. In the development way
// rig-roll's own checkout is one too. Natively none, which means anywhere.
func keptFolders() []string {
	if !inContainer() {
		return nil
	}
	keeps := []string{"/projects"}
	if src := os.Getenv("RIGROLL_SOURCE"); src != "" {
		keeps = append(keeps, src)
	}
	return keeps
}

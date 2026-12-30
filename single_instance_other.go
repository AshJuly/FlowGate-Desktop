//go:build !windows

package main

func acquireEarlySingleInstance(uniqueID string) (release func(), alreadyRunning bool) {
	return func() {}, false
}

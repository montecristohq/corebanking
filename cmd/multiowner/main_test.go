package main

import "testing"

// TestMain_Smoke runs the multiowner demo scenario and checks it completes without panic.
// Since main() uses an :memory: database, all operations should succeed.
func TestMain_Smoke(t *testing.T) {
	main()
}

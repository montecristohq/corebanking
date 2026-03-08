package main

import "testing"

// TestMain_Smoke runs the retail demo scenario and checks it completes without panic.
// Since main() uses :memory: databases, all operations should succeed.
func TestMain_Smoke(t *testing.T) {
	main()
}

package main

// buildCommit is the git commit the binary was built from, stamped in by the
// Makefile (-ldflags "-X main.buildCommit=..."); "unknown" for a plain go build.
var buildCommit = "unknown"

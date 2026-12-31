//go:build server

package main

// multiWindow is false in the server build, which has no windows of its own:
// the page runs in a browser.
const multiWindow = false

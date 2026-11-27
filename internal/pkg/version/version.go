// Package version holds the StarM-Edge release version shared by the REST API
// and the embedded admin console.
package version

// Version is the single source of truth for the release version exposed by the
// API. The frontend injects the same value from web/package.json at build time.
const Version = "1.0.0"

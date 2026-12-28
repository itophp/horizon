//go:build integration && taskeval && taskevalfull

package discovery

import "testing"

// Only an isolated evaluation test binary can select the full authorized
// directory. No HTTP parameter, environment variable or tenant setting can
// change a running service's tool policy.
func boundedProjection(n int) bool { return !testing.Testing() && n > smallCatalog }

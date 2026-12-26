//go:build !integration || !taskeval || !taskevalfull

package discovery

func boundedProjection(n int) bool { return n > smallCatalog }

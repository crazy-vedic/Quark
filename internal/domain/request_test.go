package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/crazy-vedic/quark/internal/domain"
)

func TestValidMethod(t *testing.T) {
	valid := []string{
		"GET",
		"POST",
		"TRACE",
		"PROPFIND",
		"QUERY",
		"MKCOL",
		"X-CUSTOM",
		"M_1",
		"patch",
	}
	for _, m := range valid {
		assert.NoError(t, domain.ValidMethod(m), m)
	}
	invalid := []string{"", " ", "GET ", "GE T", "GET\n", "GET/1", "(GET)", "GÉT", "GET:"}
	for _, m := range invalid {
		assert.ErrorIs(t, domain.ValidMethod(m), domain.ErrInvalidMethod, "%q", m)
	}
}

func TestCopyName(t *testing.T) {
	none := func(string) bool { return false }
	assert.Equal(t, "List copy", domain.CopyName("List", none))

	taken := map[string]bool{"List copy": true}
	assert.Equal(t, "List copy 2", domain.CopyName("List", func(n string) bool { return taken[n] }))

	taken["List copy 2"] = true
	assert.Equal(t, "List copy 3", domain.CopyName("List", func(n string) bool { return taken[n] }))

	// A gap is reused: only the names that are taken block a candidate.
	taken = map[string]bool{"List copy 2": true}
	assert.Equal(t, "List copy", domain.CopyName("List", func(n string) bool { return taken[n] }))
}

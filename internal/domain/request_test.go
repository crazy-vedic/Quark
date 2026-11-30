package domain_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func TestRequest_CheckEnabled(t *testing.T) {
	assert.NoError(t, (&domain.Request{Name: "on"}).CheckEnabled(), "the zero value is enabled")
	assert.NoError(t, (*domain.Request)(nil).CheckEnabled(), "a nil request is not disabled")

	err := (&domain.Request{Name: "off", Disabled: true}).CheckEnabled()
	require.Error(t, err)
	assert.True(t, errors.Is(err, domain.ErrRequestDisabled))
	assert.Contains(t, err.Error(), `"off"`)
}

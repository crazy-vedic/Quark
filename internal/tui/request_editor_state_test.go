package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestEditorCancelRestoresText(t *testing.T) {
	e := New(Deps{}).editor
	e.url.SetValue("https://before")
	e = e.beginURL()
	require.True(t, e.url.Focused())
	e.url.SetValue("https://after")
	e = e.cancel()
	require.Equal(t, "https://before", e.url.Value())
	require.False(t, e.url.Focused())
	require.Equal(t, noneField, e.field)

	e = e.beginBody("before")
	e.body.SetValue("after")
	e = e.cancel()
	require.Equal(t, "before", e.body.Value())
	require.False(t, e.body.Focused())
	require.Equal(t, noneField, e.field)
}

func TestRequestEditorCancelMethodKeepsTheMethod(t *testing.T) {
	e := New(Deps{}).editor
	e.method = "GET"
	e = e.beginMethod()
	require.Equal(t, "GET", e.methodInput.Value())
	e.methodInput.SetValue("PURGE")
	e = e.cancel()
	require.Equal(t, "GET", e.method)
	require.False(t, e.methodInput.Focused())
}

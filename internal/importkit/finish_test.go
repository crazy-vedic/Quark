package importkit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/fileformat"
)

func TestFinishMakesNamesUniqueAsTheyAreStored(t *testing.T) {
	root := &fileformat.Collection{
		Name:     " ",
		Requests: []*domain.Request{{Name: "a/b"}, {Name: "a-b"}, {Name: ""}},
		Environments: []fileformat.Environment{
			{Name: "z", Vars: map[string]string{"v": "{{w}}/s3cret"}},
			{Name: "a"}, {Name: "a"},
		},
		Children: []*fileformat.Collection{
			{Name: "x/y"},
			{Name: "x-y", Requests: []*domain.Request{{Name: "r"}, {Name: "r"}}},
		},
	}
	var w Warnings
	Finish(&w, root)

	assert.Equal(t, "Imported", root.Name)
	assert.Equal(t, "a-b", root.Requests[0].Name)
	assert.Equal(t, "a-b (1)", root.Requests[1].Name)
	assert.Equal(t, "Request", root.Requests[2].Name)
	assert.Equal(t, "a", root.Environments[0].Name)
	assert.Equal(t, "a (1)", root.Environments[1].Name)
	assert.Equal(t, "x-y", root.Children[0].Name)
	assert.Equal(t, "x-y (1)", root.Children[1].Name)
	assert.Equal(t, "r (1)", root.Children[1].Requests[1].Name)

	require.Len(t, w.List(), 1)
	assert.Contains(t, w.List()[0], `environment "z": the value of variable "v"`)
	assert.NotContains(t, w.List()[0], "s3cret")
}

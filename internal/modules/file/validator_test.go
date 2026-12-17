package file

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUploadValidation(t *testing.T) {
	name, mime, err := validateUpload(`C:\fakepath\example.txt`, "", []byte("hello"), 100, []string{"text/plain"})
	require.NoError(t, err)
	require.Equal(t, "example.txt", name)
	require.Equal(t, "text/plain", mime)
	for _, name := range []string{"", ".", "bad\nname", strings.Repeat("a", 256)} {
		_, err := cleanName(name)
		require.Error(t, err)
	}
	_, _, err = validateUpload("image.png", "", []byte("<html>not image</html>"), 100, []string{"image/png"})
	require.Error(t, err)
	_, _, err = validateUpload("file.txt", "", nil, 100, []string{"text/plain"})
	require.Error(t, err)
	_, _, err = validateUpload("file.txt", "", []byte("too long"), 1, []string{"text/plain"})
	require.Error(t, err)
}

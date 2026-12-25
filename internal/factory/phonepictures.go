package factory

// Pictures from the owner's phone (docs/design.md 8.11) are kept and shown as
// those he attaches on the page: saved in uploads/, named in the message and
// marked [image-N], so the page links them.

import (
	"fmt"
	"net/http"
	"strings"
)

var phoneExts = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// phonePictures saves the pictures of the message ref names and attaches them
// to its words for the Lead, m: the whole message, the files, and the images
// for a model that takes them. Call without f.mu held.
func (f *Factory) phonePictures(m *Member, text, ref string, pictures [][]byte) (string, []string, []Image, error) {
	number := ref[strings.LastIndex(ref, ":")+1:]
	files, marks, list := []string{}, []int{}, []string{}
	for i, data := range pictures {
		p, err := f.Upload(fmt.Sprintf("phone-%s-%d%s", number, i+1, phoneExts[http.DetectContentType(data)]), data)
		if err != nil {
			return "", nil, nil, err
		}
		files, marks, list = append(files, p), append(marks, i+1), append(list, fmt.Sprintf("[image-%d]", i+1))
	}
	full, images, err := f.attach(m, strings.TrimSpace(text+"\n\n"+strings.Join(list, " ")), files, marks)
	return full, files, images, err
}

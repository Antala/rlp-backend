package admin

import (
	"encoding/base64"
	"html/template"

	"rsc.io/qr"
)

// qrImage is text as a QR code, a PNG in a data URL that the page's policy allows as an image.
func qrImage(text string) (template.URL, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())), nil
}

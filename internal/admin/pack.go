package admin

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Antala/rlp-backend/internal/pack"
	"github.com/Antala/rlp-backend/internal/store"
)

// A pack zip at both of the pack's limits, with room for the form around it.
const uploadLimit = pack.ManifestLimit + pack.FilesLimit + 1<<20

type packPage struct {
	Live     *pack.Pack
	Address  string
	Problems []pack.Problem
}

func (server *Server) packPage(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	server.renderPack(response, admin, http.StatusOK, nil)
}

func (server *Server) renderPack(response http.ResponseWriter, admin store.Admin, status int, problems []pack.Problem) {
	page := packPage{Address: server.publicURL + "/v1/pack/pack.json", Problems: problems}
	if live := server.packs.Current(); live != nil {
		page.Live = &live.Pack
	}
	server.render(response, status, "pack", view{Title: "Language pack", Admin: &admin, Content: page})
}

// refusedUpload is why an upload was not published, and the status that answers it.
type refusedUpload struct {
	status   int
	problems []pack.Problem
}

func refuse(status int, where, message string) *refusedUpload {
	return &refusedUpload{status: status, problems: []pack.Problem{{Where: where, Message: message}}}
}

// publishPack checks an uploaded zip and publishes it, auditing both outcomes before either takes effect.
func (server *Server) publishPack(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	staging, err := server.packs.Staging()
	if err != nil {
		server.renderFailure(response)
		return
	}
	defer os.RemoveAll(staging)

	checked, refused, err := receivePack(response, request, staging)
	if err != nil {
		server.renderFailure(response)
		return
	}
	// The audit names only a valid id and version, never anything else from the zip.
	target := ""
	if checked.ID != "" && checked.Version != "" {
		target = checked.ID + " " + checked.Version
	}
	if refused != nil {
		if err := server.rows.AppendAudit(request.Context(), admin.ID, "pack-refused", target, server.today()); err != nil {
			server.renderFailure(response)
			return
		}
		server.renderPack(response, admin, refused.status, refused.problems)
		return
	}
	if err := server.rows.AppendAudit(request.Context(), admin.ID, "pack-published", target, server.today()); err != nil {
		server.renderFailure(response)
		return
	}
	if _, err := server.packs.Publish(filepath.Join(staging, "pack")); err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, "/admin/pack", http.StatusSeeOther)
}

// receivePack unzips the form's pack field into staging/pack and checks it.
// An error is the server's own failure; a refusal is the upload's.
func receivePack(response http.ResponseWriter, request *http.Request, staging string) (pack.Pack, *refusedUpload, error) {
	request.Body = http.MaxBytesReader(response, request.Body, uploadLimit)
	archivePath := filepath.Join(staging, "upload.zip")
	received, err := receiveFile(request, "pack", archivePath)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return pack.Pack{}, refuse(http.StatusRequestEntityTooLarge, "upload", "the zip is larger than 67 MiB"), nil
	}
	if err != nil {
		return pack.Pack{}, nil, err
	}
	if !received {
		return pack.Pack{}, refuse(http.StatusUnprocessableEntity, "upload", "choose a zip file to upload"), nil
	}

	archive, err := os.Open(archivePath)
	if err != nil {
		return pack.Pack{}, nil, err
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil {
		return pack.Pack{}, nil, err
	}
	directory := filepath.Join(staging, "pack")
	if err := os.Mkdir(directory, 0o700); err != nil {
		return pack.Pack{}, nil, err
	}
	var refusal pack.Refusal
	err = pack.Unzip(archive, info.Size(), directory)
	if errors.As(err, &refusal) {
		return pack.Pack{}, refuse(http.StatusUnprocessableEntity, "upload", refusal.Error()), nil
	}
	if err != nil {
		return pack.Pack{}, nil, err
	}
	checked, problems := pack.Check(os.DirFS(directory))
	if len(problems) > 0 {
		return checked, &refusedUpload{status: http.StatusUnprocessableEntity, problems: problems}, nil
	}
	return checked, nil, nil
}

// receiveFile writes the multipart field named field to path, reporting whether the form held it.
// A body that is not a multipart form holds no field.
func receiveFile(request *http.Request, field, path string) (bool, error) {
	reader, err := request.MultipartReader()
	if err != nil {
		return false, nil
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return false, err
		}
		if err != nil {
			return false, nil
		}
		if part.FormName() != field {
			continue
		}
		return true, writeFile(path, part)
	}
}

func writeFile(path string, content io.Reader) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, content); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

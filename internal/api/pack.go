package api

import (
	"net/http"
	"os"
	"time"

	"github.com/Antala/rlp-backend/internal/pack"
)

// getPack serves pack.json or a file it lists from the live pack, to anyone, as phones install it before they join.
func (server *Server) getPack(response http.ResponseWriter, request *http.Request) {
	path := request.PathValue("path")
	live := server.packs.Current()
	if live == nil || !live.Serves(path) {
		writeError(response, http.StatusNotFound, "not_found", "There is no such file in the language pack.", "")
		return
	}
	file, err := os.OpenInRoot(live.Directory, path)
	if err != nil {
		// A publish deleted this version after the request read it; the phone installs nothing, and the person tries again.
		writeError(response, http.StatusNotFound, "not_found", "There is no such file in the language pack.", "")
		return
	}
	defer file.Close()

	if path == pack.ManifestName {
		response.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(response, request, path, time.Time{}, file)
}

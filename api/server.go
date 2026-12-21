package api

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bducha/mbwol/grub"
)

func Handler(store *grub.Store, token string, wake func(string, string) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /boot/{id}/{config}", func(w http.ResponseWriter, r *http.Request) {
		if token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		err := store.Boot(r.PathValue("id"), r.PathValue("config"), wake)
		switch {
		case errors.Is(err, grub.ErrNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case err != nil:
			slog.Error("wake failed", "error", err)
			http.Error(w, "wake failed", http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusOK)
		}
	})
	return mux
}

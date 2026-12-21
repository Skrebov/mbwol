package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bducha/mbwol/grub"
)

func Handler(store *grub.Store, token string, wake func(string, string) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	authorize := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			next(w, r)
		}
	}
	mux.HandleFunc("GET /boot/{id}", authorize(func(w http.ResponseWriter, r *http.Request) {
		pending, err := store.Pending(r.PathValue("id"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(struct {
			Pending *grub.Pending `json:"pending"`
		}{pending}); err != nil {
			slog.Error("failed to send pending selection", "error", err)
		}
	}))
	mux.HandleFunc("POST /boot/{id}/{config}", authorize(func(w http.ResponseWriter, r *http.Request) {
		err := store.Boot(r.PathValue("id"), r.PathValue("config"), wake)
		switch {
		case errors.Is(err, grub.ErrNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case err != nil:
			slog.Error("wake failed", "error", err)
			http.Error(w, "wake failed", http.StatusInternalServerError)
		default:
			slog.Info("wake packet sent", "host", r.PathValue("id"), "choice", r.PathValue("config"))
			w.WriteHeader(http.StatusOK)
		}
	}))
	return mux
}

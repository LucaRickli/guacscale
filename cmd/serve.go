package cmd

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	frontend "github.com/lucarickli/guacscale/dist"
)

func init() {
	serveCmd.Flags().StringP("base", "b", "/admin", "HTML base path")
	viper.BindPFlag("serve.base", serveCmd.Flags().Lookup("base"))

	serveCmd.Flags().StringP("listen", "l", ":3000", "Server listen address")
	viper.BindPFlag("serve.listen", serveCmd.Flags().Lookup("listen"))

	serveCmd.Flags().String("configfile", "", "Path to optional config file. Required if provided, otherwise will check config.json if it exists.")
	viper.BindPFlag("serve.configfile", serveCmd.Flags().Lookup("configfile"))

	rootCmd.AddCommand(serveCmd)
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "A basic static web server serving embedded files",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		prefix := viper.GetString("serve.base")
		listenAddr := viper.GetString("serve.listen")
		configfile := viper.GetString("serve.configfile")

		var config []byte

		allowConfigNotExists := configfile == ""
		if configfile == "" {
			configfile = "config.json"
			log.Info().Msg("Checking for config in default config.json location")
		}

		config, err := os.ReadFile(configfile)
		if err != nil {
			if os.IsNotExist(err) && allowConfigNotExists {
				log.Info().Msg("Ignoring missing config file from default path")
			} else {
				log.Fatal().Err(err).Msg("Failed to read configfile")
			}
		} else {
			if err := json.Unmarshal(config, &map[string]any{}); err != nil {
				log.Fatal().
					Str("configfile", configfile).
					Err(err).
					Msg("Failed to parse configfile")
			}

			log.Info().Str("configfile", configfile).Msg("Loaded config")
		}

		log.Info().Str("addr", listenAddr).Str("base", prefix).Msg("Starting server")

		if err := http.ListenAndServe(listenAddr, newLoggingMiddleware(newServeHandler(prefix, frontend.Embedded, config))); err != nil {
			log.Fatal().Err(err).Msg("Failed to start server")
		}
	},
}

// newServeHandler serves the app under prefix, with headers that keep other
// sites from framing the console or holding a reference to its window.
func newServeHandler(prefix string, files fs.FS, config []byte) http.Handler {
	router := http.NewServeMux()
	subrouter := http.NewServeMux()
	fileServer := http.FileServer(http.FS(files))

	router.Handle(prefix+"/", http.StripPrefix(prefix, subrouter))

	subrouter.Handle("/", http.HandlerFunc(fileServer.ServeHTTP))

	if config != nil {
		subrouter.HandleFunc("/config.json", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, err := w.Write(config)
			if err != nil {
				log.Error().
					Err(err).
					Str("requestId", r.Context().Value("requestId").(string)).
					Msg("Failed to send response")
				http.Error(w, "", http.StatusInternalServerError)
			}
		})
	}

	subrouter.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, err := w.Write([]byte("OK"))
		if err != nil {
			log.Error().
				Err(err).
				Str("requestId", r.Context().Value("requestId").(string)).
				Msg("Failed to send response")
			http.Error(w, "", http.StatusInternalServerError)
		}
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		router.ServeHTTP(w, r)
	})
}

func newLoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		lrw := &loggingMiddlewareResponseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		ctx := r.Context()
		requestId := uuid.New()
		ctx = context.WithValue(ctx, "requestId", requestId.String())

		next.ServeHTTP(lrw, r.WithContext(ctx))

		duration := time.Since(start)

		log.Trace().
			Str("requestId", requestId.String()).
			Str("remote", r.RemoteAddr).
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Int("code", lrw.statusCode).
			Dur("duration", duration).
			Msg("Request completed")
	})
}

type loggingMiddlewareResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (lrw *loggingMiddlewareResponseWriter) WriteHeader(code int) {
	lrw.statusCode = code
	lrw.ResponseWriter.WriteHeader(code)
}

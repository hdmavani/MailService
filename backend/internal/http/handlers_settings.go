package http

import (
	"encoding/json"
	"net/http"
)

// handleGetSettings returns current settings
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	// For now, we only expose resend_api_key, and maybe others later
	// We might want to mask the key
	key, err := s.settingsRepo.Get(r.Context(), "resend_api_key")
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to get resend_api_key", "error", err)
		// Don't fail entire request, just return empty?
	}

	// Mask the key if it exists
	maskedKey := ""
	if len(key) > 4 {
		maskedKey = "..." + key[len(key)-4:]
	} else if len(key) > 0 {
		maskedKey = "***"
	}

	response := map[string]string{
		"resend_api_key": maskedKey,
		// We can return "is_configured" bool instead of the key itself for better security
		"resend_api_key_configured": "false",
	}
	if key != "" {
		response["resend_api_key_configured"] = "true"
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// handleUpdateSettings updates settings
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var input map[string]string
	if !decodeJSON(w, r, &input) {
		return
	}

	// Handle Resend API Key
	if val, ok := input["resend_api_key"]; ok {
		if val != "" {
			if err := s.settingsRepo.Set(r.Context(), "resend_api_key", val); err != nil {
				s.logger.ErrorContext(r.Context(), "failed to set resend_api_key", "error", err)
				http.Error(w, "Failed to save settings", http.StatusInternalServerError)
				return
			}
		}
	}

	w.WriteHeader(http.StatusOK)
}

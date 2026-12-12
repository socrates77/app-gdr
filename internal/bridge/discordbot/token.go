package discordbot

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"
)

// Voce del portachiavi di sistema che contiene il token del bot.
const (
	keyringService = "gdr"
	keyringUser    = "discord-bot-token"
)

// maxTokenLen è un limite largo per un token di bot (oggi circa 72
// caratteri).
const maxTokenLen = 200

// LoadToken legge il token del bot dal portachiavi; se non c'è restituisce
// ErrNotConfigured.
func LoadToken() (string, error) {
	t, err := keyring.Get(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotConfigured
	}
	if err != nil {
		return "", fmt.Errorf("portachiavi: %w", err)
	}
	return t, nil
}

// SaveToken salva il token del bot nel portachiavi.
func SaveToken(token string) error {
	if err := keyring.Set(keyringService, keyringUser, token); err != nil {
		return fmt.Errorf("portachiavi: %w", err)
	}
	return nil
}

// CleanToken ripulisce il token incollato (spazi, prefisso "Bot ") e ne
// controlla la forma. L'errore non ripete il token.
func CleanToken(s string) (string, error) {
	t := strings.TrimSpace(s)
	t = strings.TrimSpace(strings.TrimPrefix(t, "Bot "))
	if t == "" {
		return "", errors.New("token vuoto")
	}
	if len(t) > maxTokenLen || strings.Count(t, ".") != 2 {
		return "", errors.New("non sembra un token di bot: copia quello della pagina Bot del Developer Portal")
	}
	for _, r := range t {
		if r <= ' ' || r > '~' {
			return "", errors.New("il token contiene caratteri non validi")
		}
	}
	return t, nil
}

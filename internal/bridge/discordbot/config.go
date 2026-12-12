// Package discordbot è il Bridge verso Discord: un bot incorporato
// nell'app del master che pubblica la sessione con il bottone Unisciti,
// ammette i giocatori nuovi con l'approvazione del master, crea il canale
// vocale e recapita gli inviti in messaggi visibili solo al destinatario.
package discordbot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrNotConfigured indica che il bot non è ancora stato configurato con
// gdr --discord-setup.
var ErrNotConfigured = errors.New("bot Discord non configurato: lancia gdr --discord-setup")

// Config è ciò che il bot ricorda tra una sessione e l'altra. Non contiene
// segreti: il token del bot sta nel portachiavi.
type Config struct {
	GuildID   string `json:"guild_id"`   // server Discord
	ChannelID string `json:"channel_id"` // canale di testo della sessione
	MasterID  string `json:"master_id"`  // l'unico che approva i giocatori
	// Players sono i giocatori approvati, per ID utente Discord.
	Players map[string]Player `json:"players,omitempty"`
}

// Player è un giocatore approvato dal master.
type Player struct {
	Name     string    `json:"name"`
	Approved time.Time `json:"approved"`
}

// Validate controlla gli ID.
func (c *Config) Validate() error {
	for _, f := range []struct{ name, v string }{
		{"server", c.GuildID}, {"canale", c.ChannelID}, {"master", c.MasterID},
	} {
		if !IsSnowflake(f.v) {
			return fmt.Errorf("ID %s %q non valido: atteso un numero", f.name, f.v)
		}
	}
	for id := range c.Players {
		if !IsSnowflake(id) {
			return fmt.Errorf("ID giocatore %q non valido", id)
		}
	}
	return nil
}

// IsSnowflake dice se s ha la forma di un ID Discord: solo cifre, al
// massimo 20.
func IsSnowflake(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// DefaultConfigPath è discord.json nella cartella di configurazione
// dell'utente.
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cartella di configurazione: %w", err)
	}
	return filepath.Join(dir, "gdr", "discord.json"), nil
}

// LoadConfig legge la configurazione; se il file non c'è restituisce
// ErrNotConfigured.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotConfigured
	}
	if err != nil {
		return nil, fmt.Errorf("configurazione del bot: %w", err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("configurazione del bot %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("configurazione del bot %s: %w", path, err)
	}
	if c.Players == nil {
		c.Players = make(map[string]Player)
	}
	return &c, nil
}

// SaveConfig scrive la configurazione in modo atomico (file temporaneo e
// rinomina), leggibile solo dall'utente.
func SaveConfig(path string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	f, err := os.CreateTemp(dir, ".discord-*.json")
	if err != nil {
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp) // dopo la rinomina non c'è più
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("configurazione del bot: %w", err)
	}
	return nil
}

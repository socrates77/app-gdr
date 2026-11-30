package world

import "fmt"

// GMOwner è il proprietario dei token creati dal GM (PNG).
const GMOwner PlayerID = "gm"

func (wd *World) requireGM(playerID PlayerID) error {
	role, ok := wd.players[playerID]
	if !ok {
		return ErrUnknownPlayer
	}
	if role != RoleGM {
		return ErrGMOnly
	}
	return nil
}

// SpawnNPC crea un PNG del GM nella casella p. L'ID è assegnato dal mondo.
func (wd *World) SpawnNPC(playerID PlayerID, p Pos, speed, vision int, hidden bool) (Token, error) {
	if err := wd.requireGM(playerID); err != nil {
		return Token{}, fmt.Errorf("nuovo PNG: %w", err)
	}
	var id TokenID
	for {
		wd.npcSeq++
		id = TokenID(fmt.Sprintf("npc-%d", wd.npcSeq))
		if _, taken := wd.tokens[id]; !taken {
			break
		}
	}
	t := Token{ID: id, OwnerID: GMOwner, Pos: p, Speed: speed, Vision: vision, Hidden: hidden}
	if err := wd.AddToken(t); err != nil {
		wd.npcSeq--
		return Token{}, fmt.Errorf("nuovo PNG: %w", err)
	}
	return t, nil
}

// SetHidden nasconde o mostra un token ai giocatori. Solo il GM può farlo.
func (wd *World) SetHidden(playerID PlayerID, tokenID TokenID, hidden bool) (Token, error) {
	if err := wd.requireGM(playerID); err != nil {
		return Token{}, fmt.Errorf("nascondi %q: %w", tokenID, err)
	}
	t, ok := wd.tokens[tokenID]
	if !ok {
		return Token{}, fmt.Errorf("nascondi %q: %w", tokenID, ErrUnknownToken)
	}
	if t.Hidden == hidden {
		return Token{}, fmt.Errorf("nascondi %q: %w", tokenID, ErrSameState)
	}
	t.Hidden = hidden
	wd.version++
	return *t, nil
}

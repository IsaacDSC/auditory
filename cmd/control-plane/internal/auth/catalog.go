package auth

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"strings"
)

type credential struct {
	user string
	pass string
}

// Catalog guarda os pares user:pass do cadastro. O user e unico no cadastro inteiro.
type Catalog struct {
	byUser map[string]credential
}

type projectCredential struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

// ParseProjects le o JSON de CONTROL_PROJECTS e recusa cadastro vazio, incompleto ou com user repetido.
func ParseProjects(raw string) (Catalog, error) {
	if strings.TrimSpace(raw) == "" {
		return Catalog{}, fmt.Errorf("CONTROL_PROJECTS is required")
	}
	var projects map[string][]projectCredential
	if err := json.Unmarshal([]byte(raw), &projects); err != nil {
		return Catalog{}, fmt.Errorf("CONTROL_PROJECTS is invalid: %w", err)
	}
	if len(projects) == 0 {
		return Catalog{}, fmt.Errorf("CONTROL_PROJECTS has no project")
	}
	byUser := make(map[string]credential)
	for name, pairs := range projects {
		if strings.TrimSpace(name) == "" {
			return Catalog{}, fmt.Errorf("CONTROL_PROJECTS has empty project")
		}
		if len(pairs) == 0 {
			return Catalog{}, fmt.Errorf("CONTROL_PROJECTS project %s has no credential", name)
		}
		for _, pair := range pairs {
			if pair.User == "" || pair.Pass == "" {
				return Catalog{}, fmt.Errorf("CONTROL_PROJECTS has empty user or pass")
			}
			if _, exists := byUser[pair.User]; exists {
				return Catalog{}, fmt.Errorf("CONTROL_PROJECTS repeats user")
			}
			byUser[pair.User] = credential{user: pair.User, pass: pair.Pass}
		}
	}
	return Catalog{byUser: byUser}, nil
}

// Accept compara user e pass com o cadastro. O pass usa comparacao de tempo constante.
func (c Catalog) Accept(user, pass string) bool {
	cred, ok := c.byUser[user]
	if !ok {
		return false
	}
	if len(cred.pass) != len(pass) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cred.pass), []byte(pass)) == 1
}

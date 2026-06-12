package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/ssh"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/store"
)

// pemKeyRe accepts OPENSSH / RSA / EC / bare PRIVATE KEY blocks.
var pemKeyRe = regexp.MustCompile(`(?s)^-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----\n.+\n-----END [A-Z0-9 ]*PRIVATE KEY-----\s*$`)

// keyMaterial derives the real fingerprint and public key from a private key.
// Falls back to a deterministic digest-based pair for demo keys that aren't
// real parseable key material (the seeded demo key, test fixtures).
func keyMaterial(priv, name, uploadedPub string) (fingerprint, publicKey string) {
	if signer, err := ssh.ParsePrivateKey([]byte(priv)); err == nil {
		pub := signer.PublicKey()
		return ssh.FingerprintSHA256(pub),
			strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " " + name + "@cicd"
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(priv)))
	fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
	publicKey = strings.TrimSpace(uploadedPub)
	if publicKey == "" {
		publicKey = "ssh-ed25519 " + base64.RawStdEncoding.EncodeToString(sum[:16]) + " " + name + "@cicd"
	}
	return fingerprint, publicKey
}

func (s *Server) listSSHKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.Store.ListSSHKeys(r.Context())
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

type sshKeyInput struct {
	Name       string `json:"name"`
	PrivateKey string `json:"privateKey"`
	PublicKey  string `json:"publicKey"`
	Generate   bool   `json:"generate"` // server-side ed25519 generation
}

func (s *Server) createSSHKey(w http.ResponseWriter, r *http.Request) {
	var in sshKeyInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	if in.Name == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "name 必填")
		return
	}

	var priv string
	if in.Generate {
		var err error
		if priv, err = generateEd25519PEM(); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "密钥生成失败: "+err.Error())
			return
		}
	} else {
		if in.PrivateKey == "" {
			writeError(w, http.StatusBadRequest, "bad_request", "privateKey 必填（或设置 generate: true 由服务端生成）")
			return
		}
		priv = strings.ReplaceAll(strings.TrimSpace(in.PrivateKey), "\r\n", "\n")
		if !pemKeyRe.MatchString(priv) {
			writeError(w, http.StatusBadRequest, "bad_request", "私钥格式无效：应为 OpenSSH/PEM 私钥块（-----BEGIN ... PRIVATE KEY-----）")
			return
		}
	}

	fingerprint, pub := keyMaterial(priv, in.Name, in.PublicKey)
	k := &store.SSHKey{Name: in.Name, Fingerprint: fingerprint, PublicKey: pub, PrivateKey: priv}
	if err := s.Store.CreateSSHKey(r.Context(), k); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "conflict", "同名密钥已存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.KeyCreate, TargetType: "key", TargetID: k.ID, After: k.Name})
	writeJSON(w, http.StatusCreated, k)
}

// generateEd25519PEM creates a new ed25519 private key in OpenSSH PEM format.
func generateEd25519PEM() (string, error) {
	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	block, err := ssh.MarshalPrivateKey(privKey, "")
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(block)), nil
}

func (s *Server) deleteSSHKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	k, err := s.Store.GetSSHKey(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	names, err := s.Store.ServersUsingSSHKey(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	if len(names) > 0 {
		shown := names
		if len(shown) > 5 {
			shown = append(shown[:5:5], "等")
		}
		writeError(w, http.StatusConflict, "conflict",
			fmt.Sprintf("密钥正被 %d 台服务器引用（%s），请先解除绑定后再删除", len(names), strings.Join(shown, "、")))
		return
	}
	if err := s.Store.DeleteSSHKey(r.Context(), id); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.KeyDelete, TargetType: "key", TargetID: id, After: k.Name})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// revealSSHKey returns the private key plaintext; the only path that emits it.
// Mirrors revealConfig: RBAC-gated and always audited.
func (s *Server) revealSSHKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	k, err := s.Store.GetSSHKey(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.KeyReveal, TargetType: "key", TargetID: k.ID, Reason: "revealed " + k.Name})
	writeJSON(w, http.StatusOK, map[string]any{"id": k.ID, "name": k.Name, "privateKey": k.PrivateKey})
}

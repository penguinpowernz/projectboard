package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"filippo.io/cpace"

	"github.com/penguinpowernz/projectboard/pairing"
	"github.com/penguinpowernz/projectboard/remoteapi"
)

// pairNameMax caps the phone name shown in the dialog.
const pairNameMax = 64

func writeRemoteError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(remoteapi.Error{Error: msg})
}

// handlePair answers POST /api/v1/pair, the first PAKE step. It needs no
// token but answers 403 unless the Pair a phone dialog is open, and 409 while
// another phone is mid-pairing. The PAKE runs with the dialog's code and the
// associated data "projectboard-pair-v1" || this server's certificate
// fingerprint; the attempt is kept for the confirm step.
func (r *remoteServer) handlePair(w http.ResponseWriter, req *http.Request) {
	code, ok := r.pair.current()
	if !ok {
		writeRemoteError(w, http.StatusForbidden, "pairing is not open")
		return
	}
	if r.pair.pairing() != nil {
		writeRemoteError(w, http.StatusConflict, "another phone is pairing")
		return
	}
	var body remoteapi.PairRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeRemoteError(w, http.StatusBadRequest, "bad request body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > pairNameMax || len(body.Msg) == 0 {
		writeRemoteError(w, http.StatusBadRequest, "name and msg are required")
		return
	}
	r.mu.Lock()
	fp := r.fingerprint
	r.mu.Unlock()
	if fp == "" {
		writeRemoteError(w, http.StatusServiceUnavailable, "server is not ready")
		return
	}
	msg, key, err := cpace.Exchange(code, pairing.Context(pairing.AssociatedData(fp)), body.Msg)
	if err != nil {
		writeRemoteError(w, http.StatusBadRequest, "bad pairing message")
		return
	}
	id, err := r.pair.begin(name, remoteIP(req.RemoteAddr), key)
	switch err {
	case nil:
	case errPairBusy:
		writeRemoteError(w, http.StatusConflict, "another phone is pairing")
		return
	case errPairClosed:
		writeRemoteError(w, http.StatusForbidden, "pairing is not open")
		return
	default:
		writeRemoteError(w, http.StatusInternalServerError, "pairing failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(remoteapi.PairResponse{PairID: id, Msg: msg})
}

// addRemoteDevice pairs a phone: it stores d and saves the board. If the save
// fails the device is removed again and the error returned, so a phone is
// never told it is paired when the board file doesn't know it.
func (b *Board) addRemoteDevice(d *RemoteDevice) error {
	b.seenMu.Lock()
	b.Settings.RemoteAPI.Devices = append(b.Settings.RemoteAPI.Devices, d)
	b.seenMu.Unlock()
	if err := b.Save(); err != nil {
		b.revokeRemoteDevice(d.ID)
		return err
	}
	return nil
}

// handlePairConfirm answers POST /api/v1/pair/{pair_id}/confirm, the last
// PAKE step. A wrong HMAC(key, "phone") discards the attempt and counts a
// failure; the third closes the window. A right one creates the device with a
// fresh 32-byte token (only its hash is kept), saves the board and answers
// with the device id, the token sealed under the session key and
// HMAC(key, "desktop").
func (r *remoteServer) handlePairConfirm(w http.ResponseWriter, req *http.Request) {
	if !r.pair.isOpen() {
		writeRemoteError(w, http.StatusForbidden, "pairing is not open")
		return
	}
	id := req.PathValue("pair_id")
	a := r.pair.pairing()
	if a == nil || a.id != id {
		writeRemoteError(w, http.StatusNotFound, "unknown pairing")
		return
	}
	var body remoteapi.PairConfirmRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.MAC) == 0 {
		writeRemoteError(w, http.StatusBadRequest, "bad request body")
		return
	}
	if !pairing.CheckMAC(a.key, "phone", body.MAC) {
		if r.pair.fail(id) {
			writeRemoteError(w, http.StatusForbidden, "too many wrong codes; pairing stopped")
			return
		}
		writeRemoteError(w, http.StatusForbidden, "wrong code")
		return
	}
	var idRaw, tokRaw [32]byte
	if _, err := rand.Read(idRaw[:16]); err != nil {
		writeRemoteError(w, http.StatusInternalServerError, "pairing failed")
		return
	}
	if _, err := rand.Read(tokRaw[:]); err != nil {
		writeRemoteError(w, http.StatusInternalServerError, "pairing failed")
		return
	}
	token := hex.EncodeToString(tokRaw[:])
	sealed, err := pairing.SealToken(a.key, []byte(token))
	if err != nil {
		writeRemoteError(w, http.StatusInternalServerError, "pairing failed")
		return
	}
	if !r.pair.succeed(id) { // lost a race with a cancel or a newer attempt
		writeRemoteError(w, http.StatusNotFound, "unknown pairing")
		return
	}
	dev := &RemoteDevice{
		ID:        hex.EncodeToString(idRaw[:16]),
		Name:      a.name,
		TokenHash: remoteTokenHash(token),
		PairedAt:  time.Now(),
		LastAddr:  a.addr,
	}
	if err := r.u.board.addRemoteDevice(dev); err != nil {
		writeRemoteError(w, http.StatusInternalServerError, "could not save the board")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(remoteapi.PairConfirmResponse{
		DeviceID: dev.ID,
		Token:    sealed,
		MAC:      pairing.MAC(a.key, "desktop"),
	})
}

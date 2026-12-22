package evidence

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

// A collection that fails after it decided which bodies are unreferenced must
// not take a body with it: the transaction that decides is the one that has to
// commit before any file is unlinked, because the rows it rolled back to still
// point at those bodies and a deleted body cannot be rebuilt from the database.
func TestCollectKeepsTheBodiesOfARolledBackCollection(t *testing.T) {
	s, _, _ := evidenceFixture(t)

	body := []byte("collect rollback body")
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	if _, err := s.writeBody(bytes.NewReader(body), int64(len(body)), hash); err != nil {
		t.Fatal(err)
	}
	// Age the body past the 24h grace period: Collect reaps by file age, so a
	// fresh write would be skipped however old its row says it is.
	bodyPath, err := hashPath(s.Dir, hash)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(bodyPath, old, old); err != nil {
		t.Fatal(err)
	}
	const snapshotID = "collect-rollback-body"
	// A snapshot nothing binds, unreferenced past the grace period: this
	// collection deletes the row and would reap its body.
	if _, err := s.DB.Exec(`INSERT INTO traffic_evidence_snapshots
(id,source_traffic_id,captured_at,url,method,status,req_head,resp_head,req_hash,resp_hash,req_len,resp_len,unreferenced_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		snapshotID, "traffic-collect-rollback", old.Unix(), "http://collect.example/", "GET", 200,
		"", "", hash, hash, len(body), len(body), old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Exec(`DELETE FROM traffic_evidence_snapshots WHERE id=$1`, snapshotID) })

	// An unreadable directory in the blobs tree fails the walk after the body
	// above has been reaped, which rolls the whole collection back.
	unreadable := filepath.Join(s.Dir, "blobs", "zz-unreadable")
	if err := os.MkdirAll(unreadable, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unreadable, "stale.bin"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(unreadable, 0o700) })

	if err := s.Collect(context.Background(), time.Now()); err == nil {
		t.Fatal("a collection that could not read the blobs tree reported success")
	}
	var rows int
	if err := s.DB.QueryRow(`SELECT count(*) FROM traffic_evidence_snapshots WHERE id=$1`, snapshotID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("the snapshot row is gone after a rolled-back collection (%d rows)", rows)
	}
	snapshot := db.TrafficEvidenceSnapshot{ReqHash: hash, RespHash: hash, ReqLen: int64(len(body)), RespLen: int64(len(body))}
	f, _, err := s.OpenBody(snapshot, "request")
	if err != nil {
		t.Fatalf("a rolled-back collection deleted the body its surviving row references: %v", err)
	}
	f.Close()
}

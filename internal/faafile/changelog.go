package faafile

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	logTimestamp   = "2006-01-02_15-04-05.000000000-0700"
	logPermissions = 0o600
	uniqueIDOrder  = ` AS m ORDER BY m."` + uniqueID + `" COLLATE BINARY`
)

var (
	previousRegistrations = selectRecords + "FROM " + masterTable + uniqueIDOrder
	incomingRegistrations = selectRecords + "FROM " + incomingTable + uniqueIDOrder

	errInvalidLog        = errors.New("invalid transaction log")
	errInvalidSnapshotID = errors.New("blank or duplicate FAA unique ID in registration snapshot")
)

type pendingLog struct {
	tempPath  string
	finalPath string
	digest    string
}

type registrationChange struct {
	Operation string  `json:"operation"`
	UniqueID  string  `json:"uniqueId"`
	Before    *Record `json:"before,omitempty"`
	After     *Record `json:"after,omitempty"`
}

func (updater *Updater) prepareChangeLog(
	ctx context.Context, transaction *sql.Tx, hasPrevious, changed bool, dir string, started time.Time,
) (pendingLog, error) {
	if dir == "" {
		return pendingLog{}, nil
	}

	updater.logger.InfoContext(ctx, "preparing transaction log")

	file, log, err := reserveLog(ctx, dir, started)
	if err != nil {
		return pendingLog{}, err
	}

	complete := false
	defer func() {
		if !complete {
			removeTempFile(file)
		}
	}()

	hash := sha256.New()
	output := bufio.NewWriterSize(io.MultiWriter(file, hash), bufferSize)

	if changed {
		encoder := json.NewEncoder(output)
		if err := writeChanges(ctx, transaction, hasPrevious, encoder); err != nil {
			return pendingLog{}, err
		}
	}

	if err := output.Flush(); err != nil {
		return pendingLog{}, fmt.Errorf("flush prepared log: %w", err)
	}

	if err := file.Sync(); err != nil {
		return pendingLog{}, fmt.Errorf("sync prepared log: %w", err)
	}

	if err := file.Close(); err != nil {
		return pendingLog{}, fmt.Errorf("close prepared log: %w", err)
	}

	complete = true
	log.digest = hex.EncodeToString(hash.Sum(nil))

	return log, nil
}

func pendingLogPath(final string) string {
	return filepath.Join(filepath.Dir(final), "."+filepath.Base(final)+".pending")
}

func reserveLog(ctx context.Context, dir string, started time.Time) (*os.File, pendingLog, error) {
	stamp := started.Format(logTimestamp)

	for suffix := 0; ; suffix++ {
		if err := ctx.Err(); err != nil {
			return nil, pendingLog{}, fmt.Errorf("reserve transaction log: %w", err)
		}

		name := stamp
		if suffix != 0 {
			name = fmt.Sprintf("%s-%d", stamp, suffix)
		}

		final := filepath.Join(dir, name+".jsonl")
		temp := pendingLogPath(final)

		file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, logPermissions)
		if errors.Is(err, os.ErrExist) {
			continue
		}

		if err != nil {
			return nil, pendingLog{}, fmt.Errorf("create prepared log %q: %w", temp, err)
		}

		// The prepared file also reserves the final name among concurrent updates.
		_, err = os.Lstat(final)
		if errors.Is(err, os.ErrNotExist) {
			return file, pendingLog{tempPath: temp, finalPath: final}, nil
		}

		removeTempFile(file)

		if err != nil {
			return nil, pendingLog{}, fmt.Errorf("inspect transaction log %q: %w", final, err)
		}
	}
}

func (updater *Updater) finishPendingLog(ctx context.Context, database *sql.DB, expected pendingLog) error {
	transaction, err := beginUpdate(ctx, database)
	if err != nil {
		return fmt.Errorf("begin log publication: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	state, err := readUpdateState(ctx, transaction)
	if err != nil {
		return err
	}

	if err := updater.publishStoredLog(ctx, transaction, state, expected); err != nil {
		return err
	}

	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit log publication state: %w", err)
	}

	return nil
}

func (updater *Updater) publishStoredLog(
	ctx context.Context, transaction *sql.Tx, state updateState, expected pendingLog,
) error {
	if expected.finalPath != "" && expected != state.log {
		// A concurrent update may have recovered our log before we acquired the lock.
		return expected.verify(expected.finalPath, "published")
	}

	if state.log.finalPath == "" {
		return nil
	}

	if expected.finalPath == "" {
		updater.logger.InfoContext(ctx, "recovering pending transaction log", "path", state.log.finalPath)
	}

	if err := state.log.publish(); err != nil {
		return fmt.Errorf("publish transaction log %q from %q: %w", state.log.finalPath, state.log.tempPath, err)
	}

	state.log = pendingLog{}

	return writeUpdateState(ctx, transaction, state)
}

func (log pendingLog) publish() error {
	if !filepath.IsAbs(log.finalPath) || filepath.Ext(log.finalPath) != ".jsonl" ||
		log.tempPath != pendingLogPath(log.finalPath) {
		return fmt.Errorf("%w: invalid pending paths", errInvalidLog)
	}

	if _, err := os.Lstat(log.finalPath); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return fmt.Errorf("inspect final log: %w", err)
		}
		// The rename may have succeeded before the SQLite state was cleared.
		return log.verify(log.finalPath, "published")
	}

	if err := log.verify(log.tempPath, "prepared"); err != nil {
		return err
	}

	if err := os.Rename(log.tempPath, log.finalPath); err != nil {
		return fmt.Errorf("rename prepared log: %w", err)
	}

	return nil
}

func (log pendingLog) verify(path, stage string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect %s log %q: %w", stage, path, err)
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s log %q is not a regular file", errInvalidLog, stage, path)
	}

	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s log %q: %w", stage, path, err)
	}
	defer func() { _ = file.Close() }()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("read %s log %q: %w", stage, path, err)
	}

	if hex.EncodeToString(hash.Sum(nil)) != log.digest {
		return fmt.Errorf("%w: %s log %q does not match the stored SHA-256", errInvalidLog, stage, path)
	}

	return nil
}

type registrationStream struct {
	rows   *sql.Rows
	record Record
	valid  bool
}

func openRegistrationStream(ctx context.Context, transaction *sql.Tx, query string) (registrationStream, error) {
	//nolint:rowserrcheck // registrationStream.next checks the query errors when it advances the cursor.
	rows, err := transaction.QueryContext(ctx, query)
	if err != nil {
		return registrationStream{}, fmt.Errorf("open registration snapshot: %w", err)
	}

	stream := registrationStream{rows: rows}
	if err := stream.next(); err != nil {
		_ = rows.Close() //nolint:sqlclosecheck // Only a successfully opened stream is closed by the caller.

		return registrationStream{}, err
	}

	return stream, nil
}

func (stream *registrationStream) next() error {
	stream.valid = stream.rows != nil && stream.rows.Next()
	if !stream.valid {
		if stream.rows != nil {
			if err := stream.rows.Err(); err != nil {
				return fmt.Errorf("read registration snapshot: %w", err)
			}
		}

		return nil
	}

	record, err := scanRecord(stream.rows, nil)
	if err != nil {
		return err
	}

	if strings.TrimSpace(record.UniqueID) == "" || record.UniqueID == stream.record.UniqueID {
		return fmt.Errorf("%w: %q", errInvalidSnapshotID, record.UniqueID)
	}

	stream.record = record

	return nil
}

// writeChanges merges two ordered streams so memory use does not grow with the dataset.
func writeChanges(ctx context.Context, transaction *sql.Tx, hasPrevious bool, encoder *json.Encoder) error {
	var before registrationStream

	if hasPrevious {
		var err error

		before, err = openRegistrationStream(ctx, transaction, previousRegistrations)
		if err != nil {
			return err
		}
		defer func() { _ = before.rows.Close() }()
	}

	after, err := openRegistrationStream(ctx, transaction, incomingRegistrations)
	if err != nil {
		return err
	}
	defer func() { _ = after.rows.Close() }()

	return mergeChanges(encoder, &before, &after)
}

func mergeChanges(encoder *json.Encoder, before, after *registrationStream) error {
	for before.valid || after.valid {
		change, advanceBefore, advanceAfter := compareRegistrations(before, after)
		if change.Operation != "" {
			if err := encoder.Encode(change); err != nil {
				return fmt.Errorf("write transaction log: %w", err)
			}
		}

		if advanceBefore {
			if err := before.next(); err != nil {
				return err
			}
		}

		if advanceAfter {
			if err := after.next(); err != nil {
				return err
			}
		}
	}

	return nil
}

func compareRegistrations(before, after *registrationStream) (registrationChange, bool, bool) {
	switch {
	case !before.valid || (after.valid && after.record.UniqueID < before.record.UniqueID):
		return registrationChange{Operation: "added", UniqueID: after.record.UniqueID, After: &after.record}, false, true
	case !after.valid || before.record.UniqueID < after.record.UniqueID:
		return registrationChange{Operation: "deleted", UniqueID: before.record.UniqueID, Before: &before.record}, true, false
	case before.record != after.record:
		return registrationChange{
			Operation: "modified", UniqueID: after.record.UniqueID, Before: &before.record, After: &after.record,
		}, true, true
	default:
		return registrationChange{}, true, true
	}
}

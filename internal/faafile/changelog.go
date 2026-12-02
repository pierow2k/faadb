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
	// logTimestamp records the update start time to nanosecond precision, with its UTC offset.
	logTimestamp = "2006-01-02_15-04-05.000000000-0700"
	// logPermissions grants the owner access to the prepared log.
	logPermissions = 0o600
	// uniqueIDOrder makes SQLite order IDs bytewise, matching Go string comparison in the merge.
	uniqueIDOrder = ` AS m ORDER BY m."` + uniqueID + `" COLLATE BINARY`
)

var (
	previousRegistrations = selectRecords + "FROM " + masterTable + uniqueIDOrder
	incomingRegistrations = selectRecords + "FROM " + incomingTable + uniqueIDOrder

	// errInvalidLog reports log paths, file type, or contents inconsistent with the stored log.
	errInvalidLog = errors.New("invalid transaction log")
	// errInvalidSnapshotID reports a missing or repeated FAA ID while comparing snapshots.
	errInvalidSnapshotID = errors.New("blank or duplicate FAA unique ID in registration snapshot")
)

// pendingLog describes a prepared change log awaiting publication. A zero
// value denotes an update with no pending log.
type pendingLog struct {
	tempPath  string
	finalPath string
	// digest is the hex-encoded SHA-256 of the prepared file.
	digest string
}

// registrationChange is one entry in the JSON Lines change log.
type registrationChange struct {
	// Operation is "added", "modified", or "deleted".
	Operation string `json:"operation"`
	// UniqueID identifies the aircraft record across snapshots.
	UniqueID string `json:"uniqueId"`
	// Before holds the previous record for a modification or deletion.
	Before *Record `json:"before,omitempty"`
	// After holds the new record for an addition or modification.
	After *Record `json:"after,omitempty"`
}

// prepareChangeLog writes, syncs, and hashes a pending log. An empty dir
// disables logging. For unchanged input it prepares an empty log.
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

// pendingLogPath derives a hidden path beside the final log so publication can rename it in place.
func pendingLogPath(final string) string {
	return filepath.Join(filepath.Dir(final), "."+filepath.Base(final)+".pending")
}

// reserveLog exclusively creates a temporary file for an available timestamped
// log name. The caller closes the file and removes it on failure.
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

// finishPendingLog publishes a committed log and clears its recovery state
// under the writer lock. A zero expected value requests recovery.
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

// publishStoredLog publishes the pending file while transaction holds the
// writer lock. If a concurrent update already published expected, it verifies that file.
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

// publish verifies the prepared file before renaming it. An existing final
// file is accepted only if it matches the stored digest.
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

// verify checks that path is a regular file with the stored SHA-256 digest.
// stage identifies the file in errors.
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

// registrationStream tracks one current registration in a query ordered by FAA ID.
type registrationStream struct {
	rows   *sql.Rows
	record Record
	// valid reports whether record is available for comparison.
	valid bool
}

// openRegistrationStream opens the ordered query and advances to its first
// record. The caller closes the returned stream's rows on success.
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

// next advances to a new registration, rejecting blank or repeated IDs.
// End of input clears valid without an error.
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

// writeChanges streams differences in FAA ID order to encoder. With no
// previous snapshot, every incoming registration is an addition.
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

// mergeChanges advances whichever stream has the lower FAA ID, or both
// when the IDs match. It encodes changes before advancing either stream.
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

// compareRegistrations compares the current FAA IDs and returns a change
// and flags for which streams to advance. Record pointers borrow the current
// stream values and must be consumed before advancing. At least one stream must be valid.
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

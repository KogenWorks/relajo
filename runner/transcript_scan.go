package runner

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
)

const scannedTailBytes = 64

type transcriptTotals struct {
	ScannedBytes     int64
	ScannedTail      []byte
	Compactions      int
	LastCompactionAt int64
	UserTurns        int
}

func (totals *transcriptTotals) addLine(harness string, line []byte) {
	var raw map[string]any
	if json.Unmarshal(bytes.TrimSpace(line), &raw) != nil {
		return
	}
	ev := extractEvent(harness, raw)
	if ev.Compaction {
		totals.Compactions++
		if !ev.Time.IsZero() {
			totals.LastCompactionAt = max(totals.LastCompactionAt, ev.Time.Unix())
		}
	}
	if ev.isUserTurn() {
		totals.UserTurns++
	}
}

func (s *Store) scanTranscript(ctx context.Context, harness, path string) (totals transcriptTotals, err error) {
	if !ValidHarness(harness) || path == "" {
		return transcriptTotals{}, nil
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return transcriptTotals{}, nil
	}
	if err != nil {
		return transcriptTotals{}, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	err = s.DB.QueryRowContext(ctx, `
		SELECT scanned_bytes, scanned_tail, compactions, last_compaction_at, user_turns
		FROM transcript_scans WHERE path = ? AND harness = ?`, path, harness).
		Scan(&totals.ScannedBytes, &totals.ScannedTail, &totals.Compactions, &totals.LastCompactionAt, &totals.UserTurns)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return transcriptTotals{}, err
	}
	stillThere, err := readScannedTail(file, totals.ScannedBytes)
	if err != nil {
		return transcriptTotals{}, err
	}
	if !bytes.Equal(stillThere, totals.ScannedTail) {
		totals = transcriptTotals{}
	}
	if _, err := file.Seek(totals.ScannedBytes, io.SeekStart); err != nil {
		return transcriptTotals{}, err
	}

	previouslyScanned := totals.ScannedBytes
	reader := bufio.NewReader(file)
	var unfinished []byte
	for {
		line, readErr := reader.ReadBytes('\n')
		if errors.Is(readErr, io.EOF) {
			unfinished = line
			break
		}
		if readErr != nil {
			return transcriptTotals{}, readErr
		}
		totals.addLine(harness, line)
		totals.ScannedBytes += int64(len(line))
	}
	if totals.ScannedBytes != previouslyScanned {
		if err := s.saveTranscriptTotals(ctx, file, harness, path, &totals); err != nil {
			return transcriptTotals{}, err
		}
	}
	totals.addLine(harness, unfinished)
	return totals, nil
}

func (s *Store) saveTranscriptTotals(ctx context.Context, file io.ReaderAt, harness, path string, totals *transcriptTotals) error {
	tail, err := readScannedTail(file, totals.ScannedBytes)
	if err != nil {
		return err
	}
	totals.ScannedTail = tail
	_, err = s.DB.ExecContext(ctx, `
		INSERT OR REPLACE INTO transcript_scans
			(path, harness, scanned_bytes, scanned_tail, compactions, last_compaction_at, user_turns)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		path, harness, totals.ScannedBytes, totals.ScannedTail, totals.Compactions, totals.LastCompactionAt, totals.UserTurns)
	return err
}

func readScannedTail(file io.ReaderAt, scannedBytes int64) ([]byte, error) {
	tail := make([]byte, min(scannedBytes, scannedTailBytes))
	read, err := file.ReadAt(tail, scannedBytes-int64(len(tail)))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return tail[:read], nil
}

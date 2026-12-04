package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pp-sem7-team/backend/internal/postgres"
	"github.com/pp-sem7-team/backend/internal/postgres/db"
)

const (
	pollInterval       = time.Second
	cleanupInterval    = time.Hour
	maxMessagesPerPoll = 10
	maxAttempts        = 5
	initialRetryDelay  = 5 * time.Second
)

type Querier interface {
	DeleteExpiredOutboxMessages(ctx context.Context, cutoff time.Time) (int64, error)
	LockNextOutboxMessage(ctx context.Context) (db.LockNextOutboxMessageRow, error)
	MarkOutboxMessagePublished(ctx context.Context, id uuid.UUID) error
	MarkOutboxMessageAttemptFailed(ctx context.Context, arg db.MarkOutboxMessageAttemptFailedParams) error
	WithTx(tx pgx.Tx) *db.Queries
}

type Publisher interface {
	PublishCommand(ctx context.Context, routingKey, messageID string, body []byte) error
}

type Worker struct {
	database  *postgres.DB
	querier   Querier
	publisher Publisher
	retention time.Duration
	log       *slog.Logger
}

func NewWorker(
	database *postgres.DB,
	querier Querier,
	publisher Publisher,
	retention time.Duration,
	log *slog.Logger,
) *Worker {
	return &Worker{
		database:  database,
		querier:   querier,
		publisher: publisher,
		retention: retention,
		log:       log,
	}
}

func (w *Worker) Run(ctx context.Context) {
	pollTicker := time.NewTicker(pollInterval)
	defer pollTicker.Stop()

	cleanupTicker := time.NewTicker(cleanupInterval)
	defer cleanupTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-pollTicker.C:
			w.poll(ctx)
		case <-cleanupTicker.C:
			w.cleanup(ctx)
		}
	}
}

func (w *Worker) poll(ctx context.Context) {
	for range maxMessagesPerPoll {
		if ctx.Err() != nil {
			return
		}
		if !w.processNext(ctx) {
			return
		}
	}
}

func (w *Worker) processNext(ctx context.Context) bool {
	tx, err := w.database.Pool.Begin(ctx)
	if err != nil {
		w.log.Error("failed to begin outbox transaction", "error", err)
		return false
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	queries := w.querier.WithTx(tx)
	message, err := queries.LockNextOutboxMessage(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		w.log.Error("failed to lock outbox message", "error", err)
		return false
	}

	attempt := message.AttemptCount + 1
	publishErr := w.publisher.PublishCommand(
		ctx,
		message.MessageType,
		message.ID.String(),
		message.Payload,
	)

	var failure db.MarkOutboxMessageAttemptFailedParams
	if publishErr != nil {
		if ctx.Err() != nil {
			return false
		}

		w.log.Warn("failed to publish outbox message",
			"error", publishErr,
			"outbox_id", message.ID,
			"message_type", message.MessageType,
			"attempt", attempt,
		)

		failure = buildAttemptFailedParams(message.ID, attempt, publishErr)
		err = queries.MarkOutboxMessageAttemptFailed(ctx, failure)
	} else {
		err = queries.MarkOutboxMessagePublished(ctx, message.ID)
	}

	if err != nil {
		w.log.Error("failed to record outbox attempt",
			"error", err,
			"outbox_id", message.ID,
		)
		return false
	}

	if err := tx.Commit(ctx); err != nil {
		w.log.Error("failed to commit outbox transaction",
			"error", err,
			"outbox_id", message.ID,
		)
		return false
	}

	if publishErr == nil {
		w.log.Debug("outbox message marked as published",
			"outbox_id", message.ID,
			"message_type", message.MessageType,
		)
		return true
	}

	if failure.FailedAt != nil {
		w.log.Error("outbox publication attempts exhausted",
			"outbox_id", message.ID,
			"attempt", attempt,
		)
		return true
	}

	w.log.Info("outbox publication retry scheduled",
		"outbox_id", message.ID,
		"attempt", attempt,
		"next_attempt_at", failure.NextAttemptAt,
	)
	return true
}

func buildAttemptFailedParams(
	id uuid.UUID,
	attempt int,
	publishErr error,
) db.MarkOutboxMessageAttemptFailedParams {
	now := time.Now()
	var nextAttemptAt, failedAt *time.Time
	if attempt >= maxAttempts {
		failedAt = &now
	} else {
		delay := initialRetryDelay * time.Duration(1<<(attempt-1))
		retryAt := now.Add(delay)
		nextAttemptAt = &retryAt
	}

	return db.MarkOutboxMessageAttemptFailedParams{
		ID:            id,
		ErrorMessage:  publishErr.Error(),
		NextAttemptAt: nextAttemptAt,
		FailedAt:      failedAt,
	}
}

func (w *Worker) cleanup(ctx context.Context) {
	cutoff := time.Now().Add(-w.retention)
	deleted, err := w.querier.DeleteExpiredOutboxMessages(ctx, cutoff)
	if err != nil {
		w.log.Error("failed to delete expired outbox messages", "error", err)
		return
	}

	if deleted > 0 {
		w.log.Info("deleted expired outbox messages", "count", deleted)
	}
}

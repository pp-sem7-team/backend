package change

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/pp-sem7-team/backend/internal/broker"
	"github.com/pp-sem7-team/backend/internal/generation"
)

var (
	ErrAnalysisResultInvalidCorrelationID      = errors.New("invalid analysis result correlation_id")
	ErrAnalysisResultAnalysisIDRequired        = errors.New("analysis result analysis_id is required")
	ErrAnalysisResultStructuredChangesRequired = errors.New("analysis result structured_changes must be a non-empty array")
	ErrAnalysisResultInvalidChangeItem         = errors.New("invalid structured_changes item")
	ErrAnalysisResultUnexpectedError           = errors.New("successful analysis result must omit error")
	ErrAnalysisResultUnexpectedChanges         = errors.New("failed analysis result must omit structured_changes")
	ErrAnalysisResultErrorRequired             = errors.New("analysis result error is required for failed status")
	ErrAnalysisResultErrorDetailsRequired      = errors.New("analysis result error code and message must be non-empty")
	ErrAnalysisResultInvalidStatus             = errors.New("invalid analysis result status")
)

type AnalysisResultConsumer struct {
	service *Service
	log     *slog.Logger
}

func NewAnalysisResultConsumer(service *Service, log *slog.Logger) *AnalysisResultConsumer {
	return &AnalysisResultConsumer{
		service: service,
		log:     log,
	}
}

func (c *AnalysisResultConsumer) Handle(ctx context.Context, delivery amqp.Delivery) error {
	message, messageID, err := parseAnalysisResult(delivery)
	if err != nil {
		c.log.Warn("analysis result message rejected",
			"queue_message_id", delivery.MessageId,
			"correlation_id", delivery.CorrelationId,
			"error", err,
		)

		return broker.ErrRejectMessage
	}

	status := generation.Status(message.Status)

	if status == generation.Failed {
		c.log.Warn("analysis generation failed",
			"analysis_id", message.AnalysisID,
			"message_id", messageID,
			"error_code", message.Error.Code,
			"error_message", message.Error.Message,
		)
	}

	applied, err := c.service.ApplyAnalysisResult(
		ctx,
		message.AnalysisID,
		messageID,
		status,
		message.StructuredChanges,
	)
	if err != nil {
		return err
	}

	if !applied {
		c.log.Info("analysis result ignored",
			"analysis_id", message.AnalysisID,
			"message_id", messageID,
			"status", status,
		)
	}

	return nil
}

func parseAnalysisResult(delivery amqp.Delivery) (analysisResultMessage, uuid.UUID, error) {
	var message analysisResultMessage

	messageID, err := uuid.Parse(delivery.CorrelationId)
	if err != nil || messageID == uuid.Nil {
		return message, uuid.Nil, ErrAnalysisResultInvalidCorrelationID
	}

	if err := json.Unmarshal(delivery.Body, &message); err != nil {
		return message, uuid.Nil, err
	}

	if message.AnalysisID == uuid.Nil {
		return message, uuid.Nil, ErrAnalysisResultAnalysisIDRequired
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(delivery.Body, &fields); err != nil {
		return message, uuid.Nil, err
	}

	switch status := generation.Status(message.Status); status {
	case generation.Done:
		if generation.HasField(fields, "error") {
			return message, uuid.Nil, ErrAnalysisResultUnexpectedError
		}
		if err := validateStructuredChanges(message.StructuredChanges); err != nil {
			return message, uuid.Nil, err
		}
	case generation.Failed:
		if generation.HasField(fields, "structured_changes") {
			return message, uuid.Nil, ErrAnalysisResultUnexpectedChanges
		}
		if message.Error == nil {
			return message, uuid.Nil, ErrAnalysisResultErrorRequired
		}
		if strings.TrimSpace(message.Error.Code) == "" || strings.TrimSpace(message.Error.Message) == "" {
			return message, uuid.Nil, ErrAnalysisResultErrorDetailsRequired
		}
	default:
		return message, uuid.Nil, ErrAnalysisResultInvalidStatus
	}

	return message, messageID, nil
}

func validateStructuredChanges(raw json.RawMessage) error {
	var items []structuredChange
	if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
		return ErrAnalysisResultStructuredChangesRequired
	}

	for _, item := range items {
		switch item.Action {
		case "added", "changed", "removed":
		default:
			return ErrAnalysisResultInvalidChangeItem
		}

		if strings.TrimSpace(item.Text) == "" || strings.TrimSpace(item.EntityType) == "" ||
			strings.TrimSpace(item.EntityName) == "" || strings.TrimSpace(item.File) == "" {
			return ErrAnalysisResultInvalidChangeItem
		}
	}

	return nil
}

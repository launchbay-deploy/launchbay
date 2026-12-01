package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"launchbay/internal/logger"
	"log"

	"github.com/nats-io/nats.go"
)

var (
	natsConn *nats.Conn
)

// Initialize performs all NATS startup tasks
// NOTE: Only used for satellite broadcasts now - deploy queue moved to River
func Initialize(natsURL string) error {
	var err error
	natsConn, err = nats.Connect(natsURL)
	if err != nil {
		return fmt.Errorf("failed to connect to NATS: %w", err)
	}

	log.Println("NATS connection established (used for satellite broadcasts only)")
	return nil
}

// Close closes the NATS connection
func Close() error {
	if natsConn != nil {
		natsConn.Close()
	}
	return nil
}

// PublishBroadcastToSatellite publishes a message to all API instances for forwarding to a specific satellite
// This uses core NATS pub/sub (not JetStream) for low-latency real-time messaging
func PublishBroadcastToSatellite(ctx context.Context, satelliteID string, message interface{}) error {
	if satelliteID == "" {
		return fmt.Errorf("satelliteID is required - broadcasting to all satellites is not allowed")
	}
	if natsConn == nil {
		return fmt.Errorf("NATS connection not initialized")
	}

	broadcastMsg := struct {
		SatelliteID string      `json:"satellite_id"`
		Message     interface{} `json:"message"`
	}{
		SatelliteID: satelliteID,
		Message:     message,
	}

	body, err := json.Marshal(broadcastMsg)
	if err != nil {
		return fmt.Errorf("failed to marshal broadcast message: %w", err)
	}

	// Use core NATS publish (not JetStream) for real-time broadcast
	if err := natsConn.Publish("satellite.broadcast", body); err != nil {
		return fmt.Errorf("failed to publish broadcast message: %w", err)
	}

	log.Printf("Broadcast message published to satellite.broadcast (satellite_id: %s)", satelliteID)
	return nil
}

// MessageHandler is a function that processes a message
type MessageHandler func(ctx context.Context, body []byte) error

// Publish publishes a message to a NATS subject
func Publish(subject string, data []byte) error {
	if natsConn == nil {
		return fmt.Errorf("NATS connection not initialized")
	}
	return natsConn.Publish(subject, data)
}

// Subscribe subscribes to a NATS subject and returns an unsubscribe function
// This is a simpler version that doesn't block - caller manages subscription lifetime
func Subscribe(ctx context.Context, subject string, handler func([]byte)) (func(), error) {
	if natsConn == nil {
		return nil, fmt.Errorf("NATS connection not initialized")
	}

	sub, err := natsConn.Subscribe(subject, func(msg *nats.Msg) {
		handler(msg.Data)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to subscribe to subject %s: %w", subject, err)
	}

	logger.Debug("Subscribed to NATS subject", "subject", subject)

	// Return unsubscribe function
	return func() {
		if err := sub.Unsubscribe(); err != nil {
			logger.Error("Failed to unsubscribe from NATS subject", "subject", subject, "error", err)
		}
	}, nil
}

// SubscribeBroadcast subscribes to a subject for broadcast messages
// ALL subscribers receive the message (no queue group)
// This is ideal for broadcasting to all API instances
func SubscribeBroadcast(ctx context.Context, subject string, handler MessageHandler) error {
	if natsConn == nil {
		return fmt.Errorf("NATS connection not initialized")
	}

	// Create a regular subscription - all subscribers receive the message
	sub, err := natsConn.Subscribe(subject, func(msg *nats.Msg) {
		// Process the message
		logger.Debug("Received broadcast message", "data", string(msg.Data))
		if err := handler(ctx, msg.Data); err != nil {
			log.Printf("Error processing broadcast message from subject '%s': %v", subject, err)
		}
	})
	if err != nil {
		return fmt.Errorf("failed to subscribe to broadcast subject %s: %w", subject, err)
	}

	log.Printf("Started listening for broadcasts on subject '%s'", subject)

	// Wait for context cancellation
	<-ctx.Done()
	log.Printf("Stopping broadcast listener for subject '%s'", subject)

	// Unsubscribe
	if err := sub.Unsubscribe(); err != nil {
		return fmt.Errorf("failed to unsubscribe from broadcast subject %s: %w", subject, err)
	}

	return nil
}

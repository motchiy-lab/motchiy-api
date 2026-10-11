package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func connectMongoDB(uri string) (*mongo.Client, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, fmt.Errorf("configure MongoDB client: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Ping(ctx, nil); err != nil {
		disconnectCtx, disconnectCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer disconnectCancel()

		if disconnectErr := client.Disconnect(disconnectCtx); disconnectErr != nil {
			return nil, errors.Join(
				fmt.Errorf("ping MongoDB: %w", err),
				fmt.Errorf("disconnect MongoDB after failed ping: %w", disconnectErr),
			)
		}
		return nil, fmt.Errorf("ping MongoDB: %w", err)
	}

	return client, nil
}

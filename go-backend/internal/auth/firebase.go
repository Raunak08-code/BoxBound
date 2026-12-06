package auth

import (
	"context"
	"fmt"

	firebase "firebase.google.com/go/v4"
	firebaseauth "firebase.google.com/go/v4/auth"
)

// Identity contains only claims decoded from a Firebase-verified ID token.
type Identity struct {
	UID   string
	Name  string
	Email string
	Admin bool
}

type TokenVerifier interface {
	VerifyIDToken(context.Context, string) (Identity, error)
}

type FirebaseVerifier struct {
	client *firebaseauth.Client
}

func NewFirebaseVerifier(ctx context.Context, projectID string) (*FirebaseVerifier, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase Admin: %w", err)
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase Auth client: %w", err)
	}
	return &FirebaseVerifier{client: client}, nil
}

func (v *FirebaseVerifier) VerifyIDToken(ctx context.Context, raw string) (Identity, error) {
	token, err := v.client.VerifyIDTokenAndCheckRevoked(ctx, raw)
	if err != nil {
		return Identity{}, err
	}
	identity := Identity{UID: token.UID}
	identity.Name, _ = token.Claims["name"].(string)
	identity.Email, _ = token.Claims["email"].(string)
	identity.Admin, _ = token.Claims["admin"].(bool)
	return identity, nil
}

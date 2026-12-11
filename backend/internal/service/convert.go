package service

import (
	"encoding/hex"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	piggybankv1 "github.com/dusansimic/piggy-bank/backend/internal/gen/piggybank/v1"
)

// UserToProto converts a user row. The password hash is never exposed, only whether one exists.
func UserToProto(u sqlc.User) *piggybankv1.User {
	role := piggybankv1.UserRole_USER_ROLE_USER
	if u.Role == sqlc.UserRoleAdmin {
		role = piggybankv1.UserRole_USER_ROLE_ADMIN
	}
	return &piggybankv1.User{
		Id:          u.ID.String(),
		Username:    u.Username,
		Role:        role,
		Timezone:    u.Timezone,
		WeekStart:   int32(u.WeekStart),
		HasPassword: u.PasswordHash.Valid,
		CreatedAt:   timestamppb.New(u.CreatedAt),
	}
}

// sessionToProto converts a session row. The id is the hex of sha256(token), never the token.
func sessionToProto(s sqlc.Session, username string, currentID []byte) *piggybankv1.Session {
	out := &piggybankv1.Session{
		Id:         hex.EncodeToString(s.ID),
		UserId:     s.UserID.String(),
		Username:   username,
		CreatedAt:  timestamppb.New(s.CreatedAt),
		LastSeenAt: timestamppb.New(s.LastSeenAt),
		ExpiresAt:  timestamppb.New(s.ExpiresAt),
		UserAgent:  s.UserAgent,
		Current:    currentID != nil && string(s.ID) == string(currentID),
	}
	if s.Ip.IsValid() {
		out.Ip = s.Ip.String()
	}
	return out
}

// parseSessionID decodes the hex session id of the API.
func parseSessionID(s string) ([]byte, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		return nil, false
	}
	return b, true
}

func tsOrNil(t time.Time, valid bool) *timestamppb.Timestamp {
	if !valid {
		return nil
	}
	return timestamppb.New(t)
}

package users

import "time"

const maxAvatarSize = 256 * 1024
const maxAvatarSide = 512

type RequestUserById struct {
	ID int64 `uri:"id"`
}

type ResponseUser struct {
	ID int64
	Name string `json:"name,omitempty"`
	Avatar *string `json:"avatar,omitempty"`
	CreatedAt time.Time `swaggertype:"string" format:"date-time"`
}

type ResponseUserById struct {
	ResponseUser
}

type RequestUpdateUserProfile struct {
	Name *string `json:"name"`
}


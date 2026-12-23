package wopi

type CheckFileInfoResponse struct {
	BaseFileName            string `json:"BaseFileName"`
	Size                    int64  `json:"Size"`
	OwnerID                 string `json:"OwnerId"`
	UserID                  string `json:"UserId"`
	UserFriendlyName        string `json:"UserFriendlyName"`
	UserCanWrite            bool   `json:"UserCanWrite"`
	Version                 string `json:"Version"`
	LastModifiedTime        string `json:"LastModifiedTime"`
	PostMessageOrigin       string `json:"PostMessageOrigin"`
	SupportsLocks           bool   `json:"SupportsLocks"`
	SupportsUpdate          bool   `json:"SupportsUpdate"`
	UserCanNotWriteRelative bool   `json:"UserCanNotWriteRelative"`
}

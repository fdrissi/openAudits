package model

// StorageProvider is who keeps the files of a storage.
type StorageProvider string

const (
	// StorageProviderLocal is the folder on the computer that the server runs on.
	StorageProviderLocal        StorageProvider = "local"
	StorageProviderAmazon       StorageProvider = "amazon"
	StorageProviderBackblaze    StorageProvider = "backblaze"
	StorageProviderCloudflare   StorageProvider = "cloudflare"
	StorageProviderWasabi       StorageProvider = "wasabi"
	StorageProviderDigitalOcean StorageProvider = "digitalocean"
	StorageProviderMinIO        StorageProvider = "minio"
	StorageProviderOther        StorageProvider = "other"
)

// StoragePlace says where in the world the files of a bucket are. It never changes, because files are there.
type StoragePlace struct {
	Endpoint string `json:"endpoint"`
	Region   string `json:"region"`
	Bucket   string `json:"bucket"`
	Folder   string `json:"folder"`
	// PathStyle puts the bucket in the path of an address instead of in front of the host.
	PathStyle bool `json:"pathStyle"`
}

// SaveStorage is what PUT /api/connections/storage/{id} takes. An empty secret keeps the one that is saved.
type SaveStorage struct {
	Provider     StorageProvider `json:"provider"`
	Name         string          `json:"name"`
	StoragePlace `tstype:",extends"`
	KeyID        string `json:"keyId"`
	Secret       string `json:"secret"`
}

// Storage is one place where files are. It never holds the secret key.
type Storage struct {
	ID           string          `json:"id"`
	Provider     StorageProvider `json:"provider"`
	Name         string          `json:"name"`
	StoragePlace `tstype:",extends"`
	KeyID        string        `json:"keyId"`
	Secret       PasswordState `json:"secret"`
	// Active is the one that new files go to.
	Active bool `json:"active"`
	// Files and Bytes are what the company has there.
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

type MoveStatus string

const (
	MoveStatusRunning MoveStatus = "running"
	MoveStatusStopped MoveStatus = "stopped"
	MoveStatusDone    MoveStatus = "done"
)

// StorageMove is the last time that files were moved from one storage to another.
type StorageMove struct {
	FromID string     `json:"fromId"`
	ToID   string     `json:"toId"`
	Status MoveStatus `json:"status"`
	// Reason is why it stopped or waits. It is empty when the owner stopped it.
	Reason string `json:"reason"`
	Moved  int    `json:"moved"`
	Total  int    `json:"total"`
	// Failed is how many files stayed where they were, and Failures the first of them.
	Failed   int           `json:"failed"`
	Failures []MoveFailure `json:"failures"`
}

// MoveFailure is a file that could not be moved. AuditID is empty for the picture of a question and
// for a photo of a fix.
type MoveFailure struct {
	FileID  string `json:"fileId"`
	AuditID string `json:"auditId"`
	Name    string `json:"name"`
	Reason  string `json:"reason"`
}

// Storages is what GET /api/connections/storage returns. Move is null when nothing was ever moved.
type Storages struct {
	Storages []Storage    `json:"storages"`
	Move     *StorageMove `json:"move" tstype:"StorageMove | null,required"`
}

// StartMove asks for the files of one storage to go to the active one.
type StartMove struct {
	FromID string `json:"fromId"`
}

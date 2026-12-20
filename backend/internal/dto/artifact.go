package dto

import (
	"time"

	"github.com/google/uuid"
)

// ArtifactListResponseModel represents the public-facing artifact data in list views
type ArtifactListResponseModel struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	Checksum  string    `json:"checksum"`
	Status    string    `json:"status" enum:"pending,ready,failed"`
	CreatedAt time.Time `json:"created_at"`
}

// ArtifactDetailResponseModel represents the public-facing artifact data in detail views
type ArtifactDetailResponseModel struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	Checksum    string    `json:"checksum"`
	Status      string    `json:"status" enum:"pending,ready,failed"`
	StoragePath string    `json:"storage_path,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RequestArtifactUploadRequestModel represents the request to initiate an artifact upload
type RequestArtifactUploadRequestModel struct {
	Name     string `json:"name" minLength:"1" doc:"Name of the artifact file" example:"app-v1.0.0.tar.gz"`
	Size     int64  `json:"size" minimum:"1" maximum:"52428800" doc:"Size of the artifact in bytes (max 50MB)" example:"1024000"`
	Checksum string `json:"checksum" minLength:"64" maxLength:"64" doc:"SHA256 checksum of the artifact" example:"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`
}

// RequestArtifactUploadResponseModel represents the response when requesting an artifact upload
type RequestArtifactUploadResponseModel struct {
	ID         uuid.UUID `json:"id" doc:"Artifact ID"`
	UploadURL  string    `json:"upload_url" doc:"Presigned URL for uploading the artifact"`
	UploadType string    `json:"upload_type" enum:"gcs,s3" doc:"Where the upload URL points: gcs for Google Cloud Storage, s3 for S3 or an S3-compatible store. Either way, PUT the file to upload_url with Content-Type application/octet-stream."`
}

// CompleteArtifactUploadRequestModel represents the request to complete an artifact upload
type CompleteArtifactUploadRequestModel struct {
	Success bool `json:"success" doc:"Whether the upload was successful"`
}

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

var (
	apiURL       string
	apiKey       string
	versionID    string
	path         string
	artifactName string
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "launchbay-cli",
		Short: "LaunchBay CLI tool for artifact management and more",
	}

	uploadCmd := &cobra.Command{
		Use:   "upload",
		Short: "Upload an artifact to a version",
		RunE:  runUpload,
	}

	uploadCmd.Flags().StringVar(&apiURL, "api-url", "http://localhost:8080", "LaunchBay API URL")
	uploadCmd.Flags().StringVar(&apiKey, "api-key", "", "API key for authentication")
	uploadCmd.Flags().StringVar(&versionID, "version-id", "", "Version ID")
	uploadCmd.Flags().StringVar(&path, "path", "", "Path to the artifact file or directory")
	uploadCmd.Flags().StringVar(&artifactName, "artifact-name", "", "Name for the artifact (defaults to file/directory name)")

	uploadCmd.MarkFlagRequired("api-key")
	uploadCmd.MarkFlagRequired("version-id")
	uploadCmd.MarkFlagRequired("path")

	rootCmd.AddCommand(uploadCmd)
	rootCmd.AddCommand(newDeployCmd())

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runUpload(cmd *cobra.Command, args []string) error {
	// Check if path exists
	pathInfo, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("failed to stat path: %w", err)
	}

	// Determine the artifact name
	name := artifactName
	if name == "" {
		// Use the leaf name (basename) of the path
		name = filepath.Base(path)
	}

	// Prepare the file to upload
	var uploadPath string
	var uploadSize int64
	var cleanup func() error
	isDirectory := pathInfo.IsDir()

	if isDirectory {
		// Compress directory to tar.gz
		fmt.Printf("Compressing directory: %s\n", path)
		tarGzPath, size, err := compressDirectory(path, name)
		if err != nil {
			return fmt.Errorf("failed to compress directory: %w", err)
		}
		uploadPath = tarGzPath
		uploadSize = size
		//name = name + ".tar.gz" // Append .tar.gz to the artifact name
		cleanup = func() error {
			fmt.Printf("Cleaning up temporary file: %s\n", tarGzPath)
			return os.Remove(tarGzPath)
		}
		fmt.Printf("Compressed to: %s (%s)\n", tarGzPath, formatBytes(uploadSize))
	} else {
		// Use the file directly
		uploadPath = path
		uploadSize = pathInfo.Size()
		cleanup = func() error { return nil } // No cleanup needed for regular files
	}

	// Ensure cleanup happens
	defer func() {
		if err := cleanup(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to cleanup: %v\n", err)
		}
	}()

	// Check size limit (50MB)
	const maxSize = 50 * 1024 * 1024
	if uploadSize > maxSize {
		return fmt.Errorf("artifact size (%s) exceeds maximum allowed size (%s)", formatBytes(uploadSize), formatBytes(maxSize))
	}

	fmt.Printf("Uploading artifact: %s (%s)\n", name, formatBytes(uploadSize))

	// Lookup version to get parent IDs
	fmt.Println("Looking up version details...")
	versionLookup, err := lookupVersion()
	if err != nil {
		return fmt.Errorf("failed to lookup version: %w", err)
	}
	fmt.Printf("Version: %s\n", versionLookup.Version)

	// Calculate checksum
	fmt.Println("Calculating SHA256 checksum...")
	checksum, err := calculateChecksum(uploadPath)
	if err != nil {
		return fmt.Errorf("failed to calculate checksum: %w", err)
	}
	fmt.Printf("Checksum: %s\n", checksum)

	// Request upload URL
	fmt.Println("Requesting upload URL...")
	uploadResponse, err := requestUpload(versionLookup, name, uploadSize, checksum)
	if err != nil {
		return fmt.Errorf("failed to request upload: %w", err)
	}
	fmt.Printf("Artifact ID: %s\n", uploadResponse.ID)

	// Upload file to GCS
	fmt.Println("Uploading file to storage...")
	if err := uploadFile(uploadResponse.UploadURL, uploadPath); err != nil {
		// Mark upload as failed
		_, _ = completeUpload(versionLookup, uploadResponse.ID, false)
		return fmt.Errorf("failed to upload file: %w", err)
	}

	// Complete upload
	fmt.Println("Completing upload...")
	artifact, err := completeUpload(versionLookup, uploadResponse.ID, true)
	if err != nil {
		return fmt.Errorf("failed to complete upload: %w", err)
	}

	// Wait for status to become "ready"
	fmt.Println("Waiting for artifact to be ready...")
	if err := waitForReady(versionLookup, artifact.ID); err != nil {
		return fmt.Errorf("artifact upload failed: %w", err)
	}

	fmt.Printf("✓ Artifact uploaded successfully: %s\n", artifact.ID)
	return nil
}

func calculateChecksum(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}

	return hex.EncodeToString(hasher.Sum(nil)), nil
}

type VersionLookupResponse struct {
	ID             string `json:"id"`
	Version        string `json:"version"`
	Draft          bool   `json:"draft"`
	OrganizationID string `json:"organization_id"`
	AppGroupID     string `json:"app_group_id"`
	ApplicationID  string `json:"application_id"`
}

func lookupVersion() (*VersionLookupResponse, error) {
	url := fmt.Sprintf("%s/api/v1/versions/%s", apiURL, versionID)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("X-API-Key", apiKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("version lookup failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var versionLookup VersionLookupResponse
	if err := json.NewDecoder(resp.Body).Decode(&versionLookup); err != nil {
		return nil, err
	}

	return &versionLookup, nil
}

type RequestUploadRequest struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Checksum string `json:"checksum"`
}

type RequestUploadResponse struct {
	ID         string `json:"id"`
	UploadURL  string `json:"upload_url"`
	UploadType string `json:"upload_type"`
}

func requestUpload(versionLookup *VersionLookupResponse, name string, size int64, checksum string) (*RequestUploadResponse, error) {
	url := fmt.Sprintf("%s/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/artifacts/request-upload",
		apiURL, versionLookup.OrganizationID, versionLookup.AppGroupID, versionLookup.ApplicationID, versionID)

	reqBody := RequestUploadRequest{
		Name:     name,
		Size:     size,
		Checksum: checksum,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("request upload failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var uploadResp RequestUploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&uploadResp); err != nil {
		return nil, err
	}

	return &uploadResp, nil
}

func uploadFile(uploadURL, filePath string) error {
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	req, err := http.NewRequest("PUT", uploadURL, file)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/octet-stream")

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upload failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return nil
}

type CompleteUploadRequest struct {
	Success bool `json:"success"`
}

type ArtifactResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Checksum    string `json:"checksum"`
	Status      string `json:"status"`
	StoragePath string `json:"storage_path"`
}

func completeUpload(versionLookup *VersionLookupResponse, artifactID string, success bool) (*ArtifactResponse, error) {
	url := fmt.Sprintf("%s/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/artifacts/%s/complete-upload",
		apiURL, versionLookup.OrganizationID, versionLookup.AppGroupID, versionLookup.ApplicationID, versionID, artifactID)

	reqBody := CompleteUploadRequest{
		Success: success,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("complete upload failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var artifact ArtifactResponse
	if err := json.NewDecoder(resp.Body).Decode(&artifact); err != nil {
		return nil, err
	}

	return &artifact, nil
}

func waitForReady(versionLookup *VersionLookupResponse, artifactID string) error {
	url := fmt.Sprintf("%s/api/v1/organizations/%s/application-groups/%s/applications/%s/versions/%s/artifacts/%s",
		apiURL, versionLookup.OrganizationID, versionLookup.AppGroupID, versionLookup.ApplicationID, versionID, artifactID)

	maxRetries := 10
	for i := 0; i < maxRetries; i++ {
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return err
		}

		req.Header.Set("X-API-Key", apiKey)

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("failed to get artifact status: %d", resp.StatusCode)
		}

		var artifact ArtifactResponse
		if err := json.NewDecoder(resp.Body).Decode(&artifact); err != nil {
			resp.Body.Close()
			return err
		}
		resp.Body.Close()

		if artifact.Status == "ready" {
			return nil
		}

		if artifact.Status == "failed" {
			return fmt.Errorf("artifact status is 'failed'")
		}

		// Wait before retrying
		time.Sleep(2 * time.Second)
	}

	return fmt.Errorf("timeout waiting for artifact to become ready")
}

// compressDirectory compresses a directory to a tar.gz file
func compressDirectory(dirPath string, baseName string) (string, int64, error) {
	// Create a temporary tar.gz file
	tempFile, err := os.CreateTemp("", baseName+"-*.tar.gz")
	if err != nil {
		return "", 0, fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()

	// Create gzip writer
	gzipWriter := gzip.NewWriter(tempFile)
	defer gzipWriter.Close()

	// Create tar writer
	tarWriter := tar.NewWriter(gzipWriter)
	defer tarWriter.Close()

	// Walk the directory tree
	err = filepath.Walk(dirPath, func(filePath string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Create tar header
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return fmt.Errorf("failed to create tar header: %w", err)
		}

		// Make the path relative to the base directory
		relPath, err := filepath.Rel(dirPath, filePath)
		if err != nil {
			return fmt.Errorf("failed to get relative path: %w", err)
		}
		header.Name = relPath

		// Write header
		if err := tarWriter.WriteHeader(header); err != nil {
			return fmt.Errorf("failed to write tar header: %w", err)
		}

		// If it's a directory, we're done (no content to write)
		if info.IsDir() {
			return nil
		}

		// Open and copy file content
		file, err := os.Open(filePath)
		if err != nil {
			return fmt.Errorf("failed to open file %s: %w", filePath, err)
		}
		defer file.Close()

		if _, err := io.Copy(tarWriter, file); err != nil {
			return fmt.Errorf("failed to write file %s to tar: %w", filePath, err)
		}

		fmt.Printf("  Added: %s\n", relPath)
		return nil
	})

	if err != nil {
		tempFile.Close()
		os.Remove(tempPath)
		return "", 0, err
	}

	// Close writers to flush
	if err := tarWriter.Close(); err != nil {
		tempFile.Close()
		os.Remove(tempPath)
		return "", 0, fmt.Errorf("failed to close tar writer: %w", err)
	}

	if err := gzipWriter.Close(); err != nil {
		tempFile.Close()
		os.Remove(tempPath)
		return "", 0, fmt.Errorf("failed to close gzip writer: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		os.Remove(tempPath)
		return "", 0, fmt.Errorf("failed to close temp file: %w", err)
	}

	// Get the file size
	fileInfo, err := os.Stat(tempPath)
	if err != nil {
		os.Remove(tempPath)
		return "", 0, fmt.Errorf("failed to stat tar.gz file: %w", err)
	}

	return tempPath, fileInfo.Size(), nil
}

// formatBytes formats bytes into a human-readable string
func formatBytes(bytes int64) string {
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)

	switch {
	case bytes >= GB:
		return fmt.Sprintf("%.2f GB", float64(bytes)/float64(GB))
	case bytes >= MB:
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(MB))
	case bytes >= KB:
		return fmt.Sprintf("%.2f KB", float64(bytes)/float64(KB))
	default:
		return fmt.Sprintf("%d bytes", bytes)
	}
}

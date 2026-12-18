package storer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/container"

	"busypeople.tech/server/internal/pkg/db/repository"
)

const (
	// AzureBlobBlockSize is the size of the blocks [AzureBlob.Put] buffers
	// and stages. A body shorter than one block goes up in a single
	// request. With Azure's 50,000-block cap, it bounds a blob at about
	// 195 GiB.
	AzureBlobBlockSize = 4 << 20
	// AzureBlobConcurrency is how many blocks one Put stages at once: the
	// memory one in-flight Put holds is this many blocks.
	AzureBlobConcurrency = 2
)

// AzureBlob is a [Driver] backed by a container of an Azure Blob Storage
// account. It authenticates with Entra ID (azidentity's default
// credential: workload identity on AKS, `az login` on a workstation), or
// with the account's shared key when one is set (Azurite, for local
// development).
type AzureBlob struct {
	container *container.Client
}

// AzureBlobSettings is the Azure Blob driver configuration.
type AzureBlobSettings struct {
	// AccountURL is the account's blob endpoint,
	// https://<account>.blob.core.windows.net/ (Azurite:
	// http://127.0.0.1:10000/devstoreaccount1).
	AccountURL string `json:"account_url"`
	Container  string `json:"container"`
	// AccountKey is the account's shared key, for Azurite only: without
	// it, the driver authenticates with Entra ID. A secret, redacted in
	// outputs.
	AccountKey string `json:"account_key,omitempty"`
}

// NewAzureBlob creates an Azure Blob driver from a [DriverConfig]. The
// config's Type must be [repository.StorageTypeAzblob]; Settings is
// JSON-decoded into an [AzureBlobSettings] struct:
//
//	account_url  required, the account's blob endpoint (https, or http
//	             for Azurite).
//	container    required, an existing private container.
//	account_key  optional, the account's shared key (Azurite). When
//	             unset, azidentity's default credential is used.
//
// A PUT/DELETE round-trip against the container checks the settings.
func NewAzureBlob(ctx context.Context, cfg DriverConfig) (*AzureBlob, error) {
	if cfg.Type != repository.StorageTypeAzblob {
		return nil, fmt.Errorf("expected driver type %q, got %q", repository.StorageTypeAzblob, cfg.Type)
	}
	s, err := parseAzureBlobSettings(cfg.Settings)
	if err != nil {
		return nil, fmt.Errorf("parse azblob settings: %w", err)
	}
	client, err := newAzureBlobClient(s)
	if err != nil {
		return nil, err
	}
	inst := &AzureBlob{container: client.ServiceClient().NewContainerClient(s.Container)}
	if err = inst.startupCheck(ctx); err != nil {
		return nil, fmt.Errorf("startup check: %w", err)
	}
	return inst, nil
}

// Delete implements [Driver]. Removing a missing blob is not an error.
func (a *AzureBlob) Delete(ctx context.Context, path string) error {
	if path == "" {
		return fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	if _, err := a.container.NewBlobClient(path).Delete(ctx, nil); err != nil {
		if bloberror.HasCode(err, bloberror.BlobNotFound) {
			return nil
		}
		return fmt.Errorf("delete %q: %w", path, err)
	}
	return nil
}

// Exists implements [Driver]. Reads the blob's properties, not its body.
func (a *AzureBlob) Exists(ctx context.Context, path string) (bool, error) {
	if path == "" {
		return false, fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	if _, err := a.container.NewBlobClient(path).GetProperties(ctx, nil); err != nil {
		if bloberror.HasCode(err, bloberror.BlobNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("get properties %q: %w", path, err)
	}
	return true, nil
}

// Get implements [Driver]. Returns the blob's body; the caller must Close
// it.
func (a *AzureBlob) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	out, err := a.container.NewBlobClient(path).DownloadStream(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("get %q: %w", path, err)
	}
	return out.Body, nil
}

// Put implements [Driver]. Overwrites any blob already at the given path.
// The content is streamed in blocks of [AzureBlobBlockSize], at most
// [AzureBlobConcurrency] of them in memory at once.
func (a *AzureBlob) Put(ctx context.Context, path string, content io.Reader) error {
	if path == "" {
		return fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	if _, err := a.container.NewBlockBlobClient(path).UploadStream(ctx, content, &azblob.UploadStreamOptions{
		BlockSize:   AzureBlobBlockSize,
		Concurrency: AzureBlobConcurrency,
	}); err != nil {
		return fmt.Errorf("put %q: %w", path, err)
	}
	return nil
}

// newAzureBlobClient opens the account's client: with its shared key when
// given, else with azidentity's default credential.
func newAzureBlobClient(s AzureBlobSettings) (*azblob.Client, error) {
	if s.AccountKey != "" {
		name, err := azureAccountName(s.AccountURL)
		if err != nil {
			return nil, err
		}
		cred, err := azblob.NewSharedKeyCredential(name, s.AccountKey)
		if err != nil {
			return nil, fmt.Errorf("shared key: %w", err)
		}
		client, err := azblob.NewClientWithSharedKeyCredential(s.AccountURL, cred, nil)
		if err != nil {
			return nil, fmt.Errorf("blob client: %w", err)
		}
		return client, nil
	}
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("azure credential: %w", err)
	}
	client, err := azblob.NewClient(s.AccountURL, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("blob client: %w", err)
	}
	return client, nil
}

// azureAccountName is the account of a blob endpoint: the first label of
// <account>.blob.core.windows.net, or the first path segment of an
// Azurite URL (http://127.0.0.1:10000/devstoreaccount1).
func azureAccountName(accountURL string) (string, error) {
	u, err := url.Parse(accountURL)
	if err != nil {
		return "", fmt.Errorf("account_url: %w", err)
	}
	if host, _, found := strings.Cut(u.Hostname(), ".blob."); found && host != "" {
		return host, nil
	}
	if name, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/"); name != "" {
		return name, nil
	}
	return "", errors.New("account_url: cannot tell the account name")
}

// startupCheck performs a small put-then-delete round-trip, as the S3
// driver does, to surface a wrong account, container or role at creation
// time.
func (a *AzureBlob) startupCheck(ctx context.Context) error {
	key, err := startupCheckKey()
	if err != nil {
		return fmt.Errorf("generate probe key: %w", err)
	}
	if err = a.Put(ctx, key, strings.NewReader("ok")); err != nil {
		return fmt.Errorf("put: %w", err)
	}
	if err = a.Delete(ctx, key); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}

// parseAzureBlobSettings decodes and checks the settings blob.
func parseAzureBlobSettings(raw []byte) (AzureBlobSettings, error) {
	s := AzureBlobSettings{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, fmt.Errorf("decode settings: %w", err)
		}
	}
	s.AccountURL = strings.TrimSpace(s.AccountURL)
	s.Container = strings.TrimSpace(s.Container)
	s.AccountKey = strings.TrimSpace(s.AccountKey)
	if s.AccountURL == "" {
		return s, errors.New("account_url is required")
	}
	u, err := url.Parse(s.AccountURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return s, errors.New("account_url must be an http(s) URL")
	}
	if u.Scheme == "http" && s.AccountKey == "" {
		// Entra ID tokens are never sent over plain HTTP.
		return s, errors.New("account_url must be https without account_key")
	}
	if s.Container == "" {
		return s, errors.New("container is required")
	}
	return s, nil
}

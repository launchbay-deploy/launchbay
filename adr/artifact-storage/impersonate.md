```
import (
    "cloud.google.com/go/storage"
    "google.golang.org/api/impersonate"
    "google.golang.org/api/option"
)

func main() {
    ctx := context.Background()
    
    // Impersonate a service account
    ts, err := impersonate.CredentialsTokenSource(ctx, impersonate.CredentialsConfig{
        TargetPrincipal: "YOUR_SA@PROJECT.iam.gserviceaccount.com",
        Scopes:         []string{storage.ScopeFullControl},
    })
    if err != nil {
        log.Fatal(err)
    }
    
    client, err := storage.NewClient(ctx, option.WithTokenSource(ts))
    if err != nil {
        log.Fatal(err)
    }
    
    // Now generate signed URL with the service account
    opts := &storage.SignedURLOptions{
        GoogleAccessID: "YOUR_SA@PROJECT.iam.gserviceaccount.com",
        SignBytes: func(b []byte) ([]byte, error) {
            // Use the impersonated credentials to sign
            return impersonate.SignBytes(ctx, impersonate.SignBytesConfig{
                TargetPrincipal: "YOUR_SA@PROJECT.iam.gserviceaccount.com",
            }, b)
        },
        Method:  "GET",
        Expires: time.Now().Add(15 * time.Minute),
    }
    
    url, err := client.Bucket("bucket").SignedURL("object", opts)
}
```
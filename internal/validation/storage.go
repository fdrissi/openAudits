package validation

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"audit/internal/model"
)

// The rules of one storage. web/src/storage.ts holds the same ones, and the cases in testdata keep the two equal.
var (
	endpoint = regexp.MustCompile(`^(https?)://([a-z0-9](?:[a-z0-9.-]*[a-z0-9])?|\[[0-9a-f:.]+\])(?::([0-9]{1,5}))?$`)
	loopback = regexp.MustCompile(`^(?:localhost|127(?:\.[0-9]{1,3}){3}|\[::1\])$`)
	region   = regexp.MustCompile(`^[A-Za-z0-9-]{1,50}$`)
	bucket   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,61}[A-Za-z0-9]$`)
	folder   = regexp.MustCompile(`^[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*$`)
	outside  = regexp.MustCompile(`(?:^|/)\.\.?(?:/|$)`)
	keyID    = regexp.MustCompile(`^[!-~]{1,200}$`)
	secret   = regexp.MustCompile(`^[!-~]{1,500}$`)
)

// StorageNames are the providers that a person can choose, with their names.
var StorageNames = map[model.StorageProvider]string{
	model.StorageProviderAmazon: "Amazon S3", model.StorageProviderBackblaze: "Backblaze B2", model.StorageProviderCloudflare: "Cloudflare R2", model.StorageProviderWasabi: "Wasabi",
	model.StorageProviderDigitalOcean: "DigitalOcean Spaces", model.StorageProviderMinIO: "MinIO", model.StorageProviderOther: "Other",
}

// CleanStorage takes away what comes along when a value is copied from a page.
func CleanStorage(in model.SaveStorage) model.SaveStorage {
	const spaces = " \t\r\n"
	in.Name, in.Region, in.Bucket = strings.Trim(in.Name, spaces), strings.Trim(in.Region, spaces), strings.Trim(in.Bucket, spaces)
	in.KeyID, in.Secret = strings.Trim(in.KeyID, spaces), strings.Trim(in.Secret, spaces)
	in.Folder = strings.Trim(in.Folder, spaces+"/")
	in.Endpoint = strings.TrimRight(strings.ToLower(strings.Trim(in.Endpoint, spaces)), "/")
	if in.Endpoint != "" && !strings.Contains(in.Endpoint, "://") {
		in.Endpoint = "https://" + in.Endpoint
	}
	return in
}

// StorageProblems says what is wrong with a clean storage, by field. secretSaved is whether an empty secret can
// mean the one that is saved.
func StorageProblems(in model.SaveStorage, secretSaved bool) map[string]string {
	problems := map[string]string{}
	if StorageNames[in.Provider] == "" {
		problems["provider"] = "Choose the provider."
	}
	if utf8.RuneCountInString(in.Name) > 100 {
		problems["name"] = "Use 100 characters or fewer."
	}
	if problem := endpointProblem(in.Endpoint, in.Bucket); problem != "" {
		problems["endpoint"] = problem
	}
	switch {
	case in.Region == "":
		problems["region"] = "Type the region."
	case !region.MatchString(in.Region):
		problems["region"] = "Type the region as the provider writes it, like eu-central-1."
	}
	switch {
	case in.Bucket == "":
		problems["bucket"] = "Type the name of the bucket."
	case !bucket.MatchString(in.Bucket):
		problems["bucket"] = "Type the name of the bucket as the provider shows it."
	case strings.Contains(in.Bucket, ".") && !in.PathStyle && strings.HasPrefix(in.Endpoint, "https:"):
		// The certificate of a provider covers one name in front of its own, not two.
		problems["bucket"] = "Turn on path style for a bucket with a dot in its name."
	}
	if in.Folder != "" && (len(in.Folder) > 200 || !folder.MatchString(in.Folder) || outside.MatchString(in.Folder)) {
		problems["folder"] = "Use letters, digits, dots, hyphens and underscores, with / between folders."
	}
	switch {
	case in.KeyID == "":
		problems["keyId"] = "Type the key ID."
	case !keyID.MatchString(in.KeyID):
		problems["keyId"] = "Type the key ID as the provider shows it, without spaces."
	}
	switch {
	case in.Secret == "" && !secretSaved:
		problems["secret"] = "Type the secret key."
	case in.Secret != "" && !secret.MatchString(in.Secret):
		problems["secret"] = "Type the secret key as the provider shows it, without spaces."
	}
	return problems
}

func endpointProblem(address, bucket string) string {
	if address == "" {
		return "Type the endpoint."
	}
	parts := endpoint.FindStringSubmatch(address)
	if parts == nil {
		return "Type only the address, like https://s3.example.com."
	}
	scheme, host, port := parts[1], parts[2], parts[3]
	if n, _ := strconv.Atoi(port); port != "" && (n < 1 || n > 65535) {
		return "Type only the address, like https://s3.example.com."
	}
	if scheme == "http" && !loopback.MatchString(host) {
		return "Use https. Without encryption only a storage on this computer can be used."
	}
	if bucket != "" && strings.HasPrefix(host, strings.ToLower(bucket)+".") {
		return "Leave the bucket name out of the endpoint."
	}
	return ""
}

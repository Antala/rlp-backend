package blob

import "testing"

func TestNewS3RefusesAnEndpointThatIsNotAnHTTPOrigin(t *testing.T) {
	for _, endpoint := range []string{"", "s3.example", "ftp://s3.example", "https://", "https://s3.example/bucket"} {
		_, err := NewS3(S3Config{Endpoint: endpoint, Bucket: "rlp", AccessKey: "access", SecretKey: "secret"})

		if err == nil {
			t.Errorf("%q: accepted", endpoint)
		}
	}
}

func TestNewS3NeedsABucketAndKeys(t *testing.T) {
	for _, config := range []S3Config{
		{Endpoint: "https://s3.example", AccessKey: "access", SecretKey: "secret"},
		{Endpoint: "https://s3.example", Bucket: "rlp", SecretKey: "secret"},
		{Endpoint: "https://s3.example", Bucket: "rlp", AccessKey: "access"},
	} {
		if _, err := NewS3(config); err == nil {
			t.Errorf("%+v: accepted", config)
		}
	}
}

func TestNewS3AcceptsAnHTTPSOrigin(t *testing.T) {
	if _, err := NewS3(S3Config{Endpoint: "https://s3.fr-par.scw.cloud", Region: "fr-par", Bucket: "rlp", AccessKey: "access", SecretKey: "secret"}); err != nil {
		t.Error(err)
	}
}

package storage

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// firstByte is how long a storage may take to begin with its answer, and how long it may stand still after that.
// There is no limit on a whole file: on a slow line a large photo takes as long as it takes.
const firstByte = 30 * time.Second

// sendBuffer is how much of an upload can wait in this computer unseen. With more, a slow line that still moves
// would look like one that stands still.
const sendBuffer = 256 << 10

// S3 keeps files in a bucket of a provider that speaks the S3 API.
type S3 struct {
	client         *s3.Client
	bucket, folder string
	wait           time.Duration
}

type S3Options struct {
	// Endpoint is the address without the bucket, such as https://s3.eu-central-1.amazonaws.com.
	Endpoint, Region, Bucket string
	// Folder is where in the bucket the files go. It may be empty.
	Folder        string
	PathStyle     bool
	KeyID, Secret string
	// Wait is how long to wait for the first byte, and for the next one. Zero means 30 seconds.
	Wait time.Duration
}

// NewS3 does not call the provider yet. Everything it needs is in o: it reads no environment and no file.
func NewS3(o S3Options) *S3 {
	wait := cmp.Or(o.Wait, firstByte)
	client := secure
	if strings.HasPrefix(o.Endpoint, "http://") {
		client = plain
	}
	keys := aws.Credentials{AccessKeyID: o.KeyID, SecretAccessKey: o.Secret}
	return &S3{
		bucket: o.Bucket, folder: o.Folder, wait: wait,
		client: s3.New(s3.Options{
			BaseEndpoint: aws.String(o.Endpoint),
			Region:       o.Region,
			UsePathStyle: o.PathStyle,
			Credentials:  aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return keys, nil }),
			HTTPClient:   client,
			// Not every provider knows the newer checksums, so they are sent only where the API asks for one.
			RequestChecksumCalculation:  aws.RequestChecksumCalculationWhenRequired,
			ResponseChecksumValidation:  aws.ResponseChecksumValidationWhenRequired,
			DisableS3ExpressSessionAuth: aws.Bool(true),
			Retryer: retry.NewStandard(func(r *retry.StandardOptions) {
				r.MaxAttempts, r.MaxBackoff = 3, min(2*time.Second, wait/10)
			}),
		}),
	}
}

// plain is for a storage on this computer, and reaches no other. secure is for all the others.
var plain, secure = newClient(true), newClient(false)

func newClient(onlyHere bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if onlyHere {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			if to, err := netip.ParseAddrPort(address); err != nil || !to.Addr().Unmap().IsLoopback() {
				return errors.New("without encryption only this computer can be reached")
			}
			return nil
		}
	}
	return &http.Client{
		// The key and the signature are for one address. They are never taken to another.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := dialer.DialContext(ctx, network, address)
				if tcp, ok := conn.(*net.TCPConn); ok {
					tcp.SetWriteBuffer(sendBuffer)
				}
				return conn, err
			},
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       time.Minute,
		},
	}
}

// patience ends a call when nothing has moved for a while.
type patience struct {
	timer *time.Timer
	wait  time.Duration
	end   context.CancelFunc
}

func patient(ctx context.Context, wait time.Duration) (context.Context, *patience) {
	ctx, cancel := context.WithCancel(ctx)
	return ctx, &patience{timer: time.AfterFunc(wait, cancel), wait: wait, end: cancel}
}

func (p *patience) moved() { p.timer.Reset(p.wait) }

func (p *patience) close() {
	p.timer.Stop()
	p.end()
}

func (s *S3) at(key string) *string {
	if s.folder != "" {
		key = s.folder + "/" + key
	}
	return aws.String(key)
}

// sent is the body of an upload. Every piece that goes out shows that the line still moves.
type sent struct {
	io.ReadSeeker
	patience *patience
}

func (b sent) Read(p []byte) (int, error) {
	b.patience.moved()
	return b.ReadSeeker.Read(p)
}

func (s *S3) Put(ctx context.Context, key string, r io.ReadSeeker, size int64, contentType string) error {
	if err := check(key); err != nil {
		return err
	}
	if err := sized(r, size); err != nil {
		return err
	}
	// Less than for a download: a phone gives up after 30 seconds, and should hear before that what is wrong.
	calling, patience := patient(ctx, s.wait*2/3)
	defer patience.close()
	_, err := s.client.PutObject(calling, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: s.at(key), Body: sent{r, patience}, ContentLength: aws.Int64(size), ContentType: aws.String(contentType),
	})
	return s.problem(ctx, Writing, err)
}

// problem is problemOf for a call where a missing file can only mean a missing bucket.
func (s *S3) problem(ctx context.Context, step Step, err error) error {
	if err = problemOf(ctx, step, err); errors.Is(err, ErrNotFound) {
		return &Problem{Step: step, Kind: NoBucket, Code: "HTTP 404"}
	}
	return err
}

func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := check(key); err != nil {
		return nil, err
	}
	calling, patience := patient(ctx, s.wait)
	out, err := s.client.GetObject(calling, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: s.at(key)})
	if err != nil {
		patience.close()
		return nil, problemOf(ctx, Reading, err)
	}
	patience.timer.Stop()
	return &received{ctx, out.Body, patience}, nil
}

// received is the body of a download. It ends in an error when it stops before its end or stands still. The time
// in which nobody reads does not count.
type received struct {
	ctx      context.Context
	body     io.ReadCloser
	patience *patience
}

func (b *received) Read(p []byte) (int, error) {
	b.patience.moved()
	n, err := b.body.Read(p)
	b.patience.timer.Stop()
	if err != nil && err != io.EOF {
		err = problemOf(b.ctx, Reading, err)
	}
	return n, err
}

func (b *received) Close() error {
	b.patience.close()
	return b.body.Close()
}

func (s *S3) Delete(ctx context.Context, key string) error {
	if err := check(key); err != nil {
		return err
	}
	calling, cancel := context.WithTimeout(ctx, s.wait)
	defer cancel()
	_, err := s.client.DeleteObject(calling, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: s.at(key)})
	if err = problemOf(ctx, Deleting, err); errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *S3) Stat(ctx context.Context, key string) (Info, error) {
	if err := check(key); err != nil {
		return Info{}, err
	}
	calling, cancel := context.WithTimeout(ctx, s.wait)
	defer cancel()
	out, err := s.client.HeadObject(calling, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: s.at(key)})
	if err != nil {
		return Info{}, problemOf(ctx, Reading, err)
	}
	return Info{aws.ToInt64(out.ContentLength)}, nil
}

package storage

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"

	"github.com/aws/smithy-go"
)

// Kind is what is wrong with a storage, as far as a person can do something about it.
type Kind string

const (
	WrongKey       Kind = "wrong key"
	NoBucket       Kind = "no such bucket"
	WrongRegion    Kind = "wrong region"
	Denied         Kind = "not allowed"
	WrongClock     Kind = "wrong clock"
	NoAnswer       Kind = "no answer"
	BadCertificate Kind = "certificate not trusted"
	// Cut is an answer that stopped half way.
	Cut Kind = "cut in the middle"
	// Failed is a fault of the storage itself.
	Failed Kind = "failed"
	// Changed is a file that is not what was put there.
	Changed Kind = "not the same file"
	// Lost is a saved secret key that cannot be read any more.
	Lost Kind = "secret cannot be read"
)

// Step is what was being done.
type Step string

const (
	Writing  Step = "Writing a file"
	Reading  Step = "Reading a file"
	Deleting Step = "Deleting a file"
)

// Problem is why a storage did not do what it was asked. It never holds the words of the provider, which may repeat
// a key or a signed address.
type Problem struct {
	Step Step
	Kind Kind
	// Code is the provider's code for it when it is a known one, else the status of the answer. It is for the log.
	Code string
}

func (p *Problem) Error() string {
	text := "storage: " + string(p.Kind)
	if p.Step != "" {
		text = "storage: " + string(p.Step) + ": " + string(p.Kind)
	}
	if p.Code != "" {
		text += " (" + p.Code + ")"
	}
	return text
}

// Reason says what is wrong and what to do about it, for the person who set the storage up.
func (p *Problem) Reason() string {
	switch p.Kind {
	case WrongKey:
		return "The storage does not accept this key. Check the key ID and the secret key."
	case NoBucket:
		return "There is no bucket with this name. Check the bucket, the endpoint and the region."
	case WrongRegion:
		return "The bucket is in another region. Check the region and the endpoint."
	case Denied:
		switch p.Step {
		case Writing:
			return "This key may not write files in this bucket. Give it permission to read, write and delete."
		case Deleting:
			return "This key may not delete files in this bucket. Give it permission to read, write and delete."
		}
		return "This key may not read files in this bucket. Give it permission to read, write and delete."
	case WrongClock:
		return "The storage refused because the clock of this server is wrong. Set the clock and try again."
	case NoAnswer:
		return "The storage does not answer. Check the endpoint and the connection of this server."
	case BadCertificate:
		return "The certificate of the storage is not trusted, so nothing was sent. Check the endpoint."
	case Cut:
		return "The connection to the storage broke. Try again."
	case Changed:
		return "What came back is not what was stored."
	case Lost:
		return "The saved secret key cannot be read any more. Enter it again."
	}
	return "The storage has a fault or is busy. Try again later."
}

// codes are the answers that say what is wrong. Any other code is left out of the log as well.
var codes = map[string]Kind{
	"InvalidAccessKeyId":           WrongKey,
	"SignatureDoesNotMatch":        WrongKey,
	"InvalidToken":                 WrongKey,
	"ExpiredToken":                 WrongKey,
	"Unauthorized":                 WrongKey,
	"NoSuchBucket":                 NoBucket,
	"InvalidBucketName":            NoBucket,
	"PermanentRedirect":            WrongRegion,
	"TemporaryRedirect":            WrongRegion,
	"AuthorizationHeaderMalformed": WrongRegion,
	"AccessDenied":                 Denied,
	"AllAccessDisabled":            Denied,
	"RequestTimeTooSkewed":         WrongClock,
	"InternalError":                Failed,
	"ServiceUnavailable":           Failed,
	"SlowDown":                     Failed,
	"QuotaExceeded":                Failed,
	"RequestTimeout":               Cut,
	"IncompleteBody":               Cut,
}

// problemOf turns what the client of the provider says into a Problem, without its words. ctx is the one of the
// caller: when that has ended, it is not the fault of the storage.
func problemOf(ctx context.Context, step Step, err error) error {
	if err == nil || errors.Is(err, ErrNotFound) {
		return err
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	p := &Problem{Step: step, Kind: NoAnswer}
	var answer interface{ HTTPStatusCode() int }
	if !errors.As(err, &answer) || answer.HTTPStatusCode() == 0 {
		var certificate *tls.CertificateVerificationError
		switch {
		case errors.As(err, &certificate):
			p.Kind = BadCertificate
		case errors.Is(err, io.ErrUnexpectedEOF):
			p.Kind = Cut
		}
		return p
	}

	status, code := answer.HTTPStatusCode(), ""
	var said smithy.APIError
	if errors.As(err, &said) {
		code = said.ErrorCode()
	}
	kind, known := codes[code]
	switch {
	case known:
		p.Kind, p.Code = kind, code
		return p
	case status >= 300 && status < 400:
		p.Kind = WrongRegion
	case status == 401:
		p.Kind = WrongKey
	case status == 403:
		p.Kind = Denied
	case status == 404:
		return ErrNotFound
	default:
		p.Kind = Failed
	}
	p.Code = fmt.Sprintf("HTTP %d", status)
	return p
}

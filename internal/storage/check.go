package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"time"
)

// Check tries a storage out with a small file: it writes it, reads it back, compares it and deletes it. The first
// step that fails is in the Problem it returns.
func Check(ctx context.Context, s Storage) error {
	key, content := "test/"+rand.Text()+".txt", []byte("This file tests the connection. It can be deleted. "+rand.Text())
	if err := s.Put(ctx, key, bytes.NewReader(content), int64(len(content)), "text/plain"); err != nil {
		tidy(ctx, s, key) // it may have arrived all the same
		return err
	}
	got, err := readAll(ctx, s, key, int64(len(content)))
	switch {
	case errors.Is(err, ErrNotFound):
		err = &Problem{Step: Reading, Kind: Changed}
	case err == nil && !bytes.Equal(got, content):
		err = &Problem{Step: Reading, Kind: Changed}
	}
	if err != nil {
		tidy(ctx, s, key)
		return err
	}
	return s.Delete(ctx, key)
}

func readAll(ctx context.Context, s Storage, key string, size int64) ([]byte, error) {
	file, err := s.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, size+1))
}

// tidy tries to leave no test file behind. That it cannot is no news: the step before failed too.
func tidy(ctx context.Context, s Storage, key string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	s.Delete(ctx, key)
}

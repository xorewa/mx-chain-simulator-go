package config

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"

	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/pelletier/go-toml"
)

// TOMLFileIdentity describes the exact bytes consumed by the existing TOML
// decoder. It carries no path or decoded configuration values.
type TOMLFileIdentity struct {
	Size   int
	SHA256 string
}

type countedDigest struct {
	hash.Hash
	size int
}

func (d *countedDigest) Write(p []byte) (int, error) {
	n, err := d.Hash.Write(p)
	d.size += n
	return n, err
}

// LoadTOMLWithIdentity uses the same native file opener and TOML decoder as
// core.LoadTomlFile. The digest observes the decoder's one complete read, so
// an input identity cannot refer to a second read of another file version.
func LoadTOMLWithIdentity(dest interface{}, filename string) (TOMLFileIdentity, error) {
	file, err := core.OpenFile(filename)
	if err != nil {
		return TOMLFileIdentity{}, err
	}
	defer func() { _ = file.Close() }()

	digest := &countedDigest{Hash: sha256.New()}
	if err = toml.NewDecoder(io.TeeReader(file, digest)).Decode(dest); err != nil {
		return TOMLFileIdentity{}, err
	}

	return TOMLFileIdentity{Size: digest.size, SHA256: hex.EncodeToString(digest.Sum(nil))}, nil
}

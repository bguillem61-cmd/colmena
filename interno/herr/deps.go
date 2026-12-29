// Paquete herr fija las bibliotecas externas del proyecto para que nadie cambie go.mod.
package herr

import (
	_ "github.com/btcsuite/btcd/btcutil/hdkeychain"
	_ "github.com/caddyserver/certmagic"
	_ "github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	_ "github.com/ethereum/go-ethereum/accounts/keystore"
	_ "github.com/ethereum/go-ethereum/ethclient"
	_ "github.com/tyler-smith/go-bip39"
	_ "go.etcd.io/bbolt"
	_ "golang.org/x/sys/cpu"
	_ "golang.org/x/time/rate"
)

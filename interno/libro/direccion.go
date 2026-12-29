package libro

import (
	"encoding/hex"

	"github.com/ethereum/go-ethereum/common"
)

// textoDir es la forma canónica de una dirección, igual que sobre.Dir pero sin calcular mayúsculas.
func textoDir(a common.Address) string { return "0x" + hex.EncodeToString(a[:]) }

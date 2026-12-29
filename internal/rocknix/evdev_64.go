//go:build amd64 || arm64 || riscv64 || mips64 || mips64le || ppc64 || ppc64le || s390x

package rocknix

const inputEventSize = inputEventSize64

func decodeInputEvent(b []byte) (evdevEvent, bool) {
	return DecodeInputEvent24(b)
}

//go:build 386 || arm || mips || mipsle

package rocknix

const inputEventSize = inputEventSize32

func decodeInputEvent(b []byte) (evdevEvent, bool) {
	return DecodeInputEvent16(b)
}

package sdl2

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// SDL2 constants verified against SDL 2.32.x ABI.
const (
	INIT_VIDEO          uint32 = 0x00000020
	INIT_JOYSTICK       uint32 = 0x00000200
	INIT_GAMECONTROLLER uint32 = 0x00002000

	WINDOWPOS_CENTERED uint32 = 0x2FFF0000

	WINDOW_FULLSCREEN         uint32 = 0x00000001
	WINDOW_SHOWN              uint32 = 0x00000004
	WINDOW_RESIZABLE          uint32 = 0x00000020
	WINDOW_FULLSCREEN_DESKTOP uint32 = 0x00001001

	RENDERER_SOFTWARE    uint32 = 0x00000001
	RENDERER_ACCELERATED uint32 = 0x00000002
	RENDERER_PRESENTVSYNC uint32 = 0x00000004

	// SDL_PIXELFORMAT_ABGR8888 matches Go image.RGBA byte order [R,G,B,A] on little-endian CPUs.
	PIXELFORMAT_ABGR8888 uint32 = 0x16762004
	TEXTUREACCESS_STREAMING int32 = 1

	DISABLE int32 = 0

	// Event types
	QUIT                    uint32 = 0x100
	WINDOWEVENT             uint32 = 0x200
	KEYDOWN                 uint32 = 0x300
	KEYUP                   uint32 = 0x301
	JOYHATMOTION            uint32 = 0x602
	JOYBUTTONDOWN           uint32 = 0x603
	JOYBUTTONUP             uint32 = 0x604
	JOYDEVICEADDED          uint32 = 0x605
	JOYDEVICEREMOVED        uint32 = 0x606
	CONTROLLERAXISMOTION    uint32 = 0x650
	CONTROLLERBUTTONDOWN    uint32 = 0x651
	CONTROLLERBUTTONUP      uint32 = 0x652
	CONTROLLERDEVICEADDED   uint32 = 0x653
	CONTROLLERDEVICEREMOVED uint32 = 0x654

	// Hat values
	HAT_UP    uint8 = 0x01
	HAT_RIGHT uint8 = 0x02
	HAT_DOWN  uint8 = 0x04
	HAT_LEFT  uint8 = 0x08

	// SDL_GameControllerButton values
	CONTROLLER_BUTTON_A             uint8 = 0
	CONTROLLER_BUTTON_B             uint8 = 1
	CONTROLLER_BUTTON_X             uint8 = 2
	CONTROLLER_BUTTON_Y             uint8 = 3
	CONTROLLER_BUTTON_BACK          uint8 = 4
	CONTROLLER_BUTTON_GUIDE         uint8 = 5
	CONTROLLER_BUTTON_START         uint8 = 6
	CONTROLLER_BUTTON_LEFTSTICK     uint8 = 7
	CONTROLLER_BUTTON_RIGHTSTICK    uint8 = 8
	CONTROLLER_BUTTON_LEFTSHOULDER  uint8 = 9
	CONTROLLER_BUTTON_RIGHTSHOULDER uint8 = 10
	CONTROLLER_BUTTON_DPAD_UP       uint8 = 11
	CONTROLLER_BUTTON_DPAD_DOWN     uint8 = 12
	CONTROLLER_BUTTON_DPAD_LEFT     uint8 = 13
	CONTROLLER_BUTTON_DPAD_RIGHT    uint8 = 14

	// SDL_GameControllerAxis values
	CONTROLLER_AXIS_LEFTX        uint8 = 0
	CONTROLLER_AXIS_LEFTY        uint8 = 1
	CONTROLLER_AXIS_TRIGGERLEFT  uint8 = 4
	CONTROLLER_AXIS_TRIGGERRIGHT uint8 = 5

	// SDL_Keycode values
	K_RETURN    int32 = '\r'
	K_ESCAPE    int32 = '\x1b'
	K_BACKSPACE int32 = '\b'
	K_TAB       int32 = '\t'
	K_SPACE     int32 = ' '
	K_RIGHT     int32 = 0x4000004f
	K_LEFT      int32 = 0x40000050
	K_DOWN      int32 = 0x40000051
	K_UP        int32 = 0x40000052
	K_F1        int32 = 0x4000003a
	K_HOME      int32 = 0x4000004a
	K_F15       int32 = 0x4000006a
	K_F16       int32 = 0x4000006b
	K_F17       int32 = 0x4000006c
	K_F18       int32 = 0x4000006d
	K_F19       int32 = 0x4000006e
	K_F20       int32 = 0x4000006f
	K_F21       int32 = 0x40000070
	K_F22       int32 = 0x40000071
	K_F23       int32 = 0x40000072
	K_F24       int32 = 0x40000073
	K_MENU      int32 = 0x40000076
	K_AC_HOME   int32 = 0x4000010d
	K_a         int32 = 'a'
	K_d         int32 = 'd'
	K_e         int32 = 'e'
	K_f         int32 = 'f'
	K_q         int32 = 'q'
	K_s         int32 = 's'
	K_w         int32 = 'w'
	K_x         int32 = 'x'
	K_y         int32 = 'y'
	K_z         int32 = 'z'
)

type Event struct {
	Type   uint32
	Sym    int32 // KEYDOWN/KEYUP
	Repeat uint8 // KEYDOWN/KEYUP
	Which  int32 // Controller/Joystick instance or index
	Button uint8 // Controller/Joystick button
	Axis   uint8 // Controller axis
	Hat    uint8 // Joy hat index
	Value  int16 // Axis value or hat bitmask
}

type Library struct {
	handle uintptr

	fnInit                     func(flags uint32) int32
	fnQuit                     func()
	fnSetHint                  func(name, value string) int32
	fnGetError                 func() string
	fnCreateWindow             func(title string, x, y, w, h int32, flags uint32) uintptr
	fnDestroyWindow            func(window uintptr)
	fnGetWindowSize            func(window uintptr, w, h *int32)
	fnCreateRenderer           func(window uintptr, index int32, flags uint32) uintptr
	fnDestroyRenderer          func(renderer uintptr)
	fnRenderSetLogicalSize     func(renderer uintptr, w, h int32) int32
	fnCreateTexture            func(renderer uintptr, format uint32, access, w, h int32) uintptr
	fnDestroyTexture           func(texture uintptr)
	fnUpdateTexture            func(texture, rect, pixels uintptr, pitch int32) int32
	fnRenderClear              func(renderer uintptr) int32
	fnRenderCopy               func(renderer, texture, srcrect, dstrect uintptr) int32
	fnRenderPresent            func(renderer uintptr)
	fnPollEvent                func(event *byte) int32
	fnWaitEventTimeout         func(event *byte, timeout int32) int32
	fnNumJoysticks             func() int32
	fnIsGameController         func(index int32) int32
	fnGameControllerOpen       func(index int32) uintptr
	fnGameControllerClose      func(gc uintptr)
	fnGameControllerName       func(gc uintptr) uintptr
	fnGameControllerMapping    func(gc uintptr) uintptr
	fnFree                     func(ptr uintptr)
	fnGameControllerAddMapping func(mapping string) int32
	fnJoystickOpen                func(index int32) uintptr
	fnJoystickClose               func(joy uintptr)
	fnJoystickGetDeviceInstanceID func(index int32) int32
	fnJoystickInstanceID          func(joy uintptr) int32
	fnGameControllerGetJoystick   func(gc uintptr) uintptr
	fnJoystickName                func(joy uintptr) uintptr
	fnShowCursor                  func(toggle int32) int32
	fnGetTicks                 func() uint32
}

var libraryCandidates = []string{
	"libSDL2-2.0.so.0",
	"/usr/lib/libSDL2-2.0.so.0",
	"/usr/lib/aarch64-linux-gnu/libSDL2-2.0.so.0",
	"/usr/lib/x86_64-linux-gnu/libSDL2-2.0.so.0",
}

func Load() (*Library, error) {
	var handle uintptr
	var lastErr error
	for _, cand := range libraryCandidates {
		h, err := purego.Dlopen(cand, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err == nil {
			handle = h
			break
		}
		lastErr = err
	}
	if handle == 0 {
		return nil, fmt.Errorf("dlopen libSDL2-2.0.so.0 failed: %w", lastErr)
	}

	l := &Library{handle: handle}
	purego.RegisterLibFunc(&l.fnInit, handle, "SDL_Init")
	purego.RegisterLibFunc(&l.fnQuit, handle, "SDL_Quit")
	purego.RegisterLibFunc(&l.fnSetHint, handle, "SDL_SetHint")
	purego.RegisterLibFunc(&l.fnGetError, handle, "SDL_GetError")
	purego.RegisterLibFunc(&l.fnCreateWindow, handle, "SDL_CreateWindow")
	purego.RegisterLibFunc(&l.fnDestroyWindow, handle, "SDL_DestroyWindow")
	purego.RegisterLibFunc(&l.fnGetWindowSize, handle, "SDL_GetWindowSize")
	purego.RegisterLibFunc(&l.fnCreateRenderer, handle, "SDL_CreateRenderer")
	purego.RegisterLibFunc(&l.fnDestroyRenderer, handle, "SDL_DestroyRenderer")
	purego.RegisterLibFunc(&l.fnRenderSetLogicalSize, handle, "SDL_RenderSetLogicalSize")
	purego.RegisterLibFunc(&l.fnCreateTexture, handle, "SDL_CreateTexture")
	purego.RegisterLibFunc(&l.fnDestroyTexture, handle, "SDL_DestroyTexture")
	purego.RegisterLibFunc(&l.fnUpdateTexture, handle, "SDL_UpdateTexture")
	purego.RegisterLibFunc(&l.fnRenderClear, handle, "SDL_RenderClear")
	purego.RegisterLibFunc(&l.fnRenderCopy, handle, "SDL_RenderCopy")
	purego.RegisterLibFunc(&l.fnRenderPresent, handle, "SDL_RenderPresent")
	purego.RegisterLibFunc(&l.fnPollEvent, handle, "SDL_PollEvent")
	purego.RegisterLibFunc(&l.fnWaitEventTimeout, handle, "SDL_WaitEventTimeout")
	purego.RegisterLibFunc(&l.fnNumJoysticks, handle, "SDL_NumJoysticks")
	purego.RegisterLibFunc(&l.fnIsGameController, handle, "SDL_IsGameController")
	purego.RegisterLibFunc(&l.fnGameControllerOpen, handle, "SDL_GameControllerOpen")
	purego.RegisterLibFunc(&l.fnGameControllerClose, handle, "SDL_GameControllerClose")
	if _, err := purego.Dlsym(handle, "SDL_GameControllerName"); err == nil {
		purego.RegisterLibFunc(&l.fnGameControllerName, handle, "SDL_GameControllerName")
	}
	if _, err := purego.Dlsym(handle, "SDL_GameControllerMapping"); err == nil {
		purego.RegisterLibFunc(&l.fnGameControllerMapping, handle, "SDL_GameControllerMapping")
	}
	if _, err := purego.Dlsym(handle, "SDL_free"); err == nil {
		purego.RegisterLibFunc(&l.fnFree, handle, "SDL_free")
	}
	purego.RegisterLibFunc(&l.fnGameControllerAddMapping, handle, "SDL_GameControllerAddMapping")
	purego.RegisterLibFunc(&l.fnJoystickOpen, handle, "SDL_JoystickOpen")
	purego.RegisterLibFunc(&l.fnJoystickClose, handle, "SDL_JoystickClose")
	if _, err := purego.Dlsym(handle, "SDL_JoystickGetDeviceInstanceID"); err == nil {
		purego.RegisterLibFunc(&l.fnJoystickGetDeviceInstanceID, handle, "SDL_JoystickGetDeviceInstanceID")
	}
	if _, err := purego.Dlsym(handle, "SDL_JoystickInstanceID"); err == nil {
		purego.RegisterLibFunc(&l.fnJoystickInstanceID, handle, "SDL_JoystickInstanceID")
	}
	if _, err := purego.Dlsym(handle, "SDL_GameControllerGetJoystick"); err == nil {
		purego.RegisterLibFunc(&l.fnGameControllerGetJoystick, handle, "SDL_GameControllerGetJoystick")
	}
	if _, err := purego.Dlsym(handle, "SDL_JoystickName"); err == nil {
		purego.RegisterLibFunc(&l.fnJoystickName, handle, "SDL_JoystickName")
	}
	purego.RegisterLibFunc(&l.fnShowCursor, handle, "SDL_ShowCursor")
	purego.RegisterLibFunc(&l.fnGetTicks, handle, "SDL_GetTicks")
	return l, nil
}

func (l *Library) Init(flags uint32) error {
	if l.fnInit(flags) != 0 {
		return fmt.Errorf("SDL_Init failed: %s", l.fnGetError())
	}
	return nil
}

func (l *Library) Quit() {
	l.fnQuit()
}

func (l *Library) SetHint(name, value string) {
	l.fnSetHint(name, value)
}

func (l *Library) GetError() string {
	return l.fnGetError()
}

func (l *Library) ShowCursor(toggle int32) {
	l.fnShowCursor(toggle)
}

func (l *Library) GetTicks() uint32 {
	return l.fnGetTicks()
}

func (l *Library) CreateWindow(title string, w, h int32, windowed bool) (uintptr, error) {
	flags := WINDOW_SHOWN | WINDOW_FULLSCREEN_DESKTOP
	if windowed {
		flags = WINDOW_SHOWN | WINDOW_RESIZABLE
	}
	win := l.fnCreateWindow(title, int32(WINDOWPOS_CENTERED), int32(WINDOWPOS_CENTERED), w, h, flags)
	if win == 0 {
		return 0, fmt.Errorf("SDL_CreateWindow failed: %s", l.fnGetError())
	}
	return win, nil
}

func (l *Library) DestroyWindow(win uintptr) {
	if win != 0 {
		l.fnDestroyWindow(win)
	}
}

func (l *Library) GetWindowSize(win uintptr) (int32, int32) {
	var w, h int32
	l.fnGetWindowSize(win, &w, &h)
	return w, h
}

func (l *Library) CreateRenderer(win uintptr) (uintptr, error) {
	ren := l.fnCreateRenderer(win, -1, RENDERER_ACCELERATED|RENDERER_PRESENTVSYNC)
	if ren == 0 {
		ren = l.fnCreateRenderer(win, -1, RENDERER_ACCELERATED)
	}
	if ren == 0 {
		ren = l.fnCreateRenderer(win, -1, RENDERER_SOFTWARE)
	}
	if ren == 0 {
		return 0, fmt.Errorf("SDL_CreateRenderer failed: %s", l.fnGetError())
	}
	return ren, nil
}

func (l *Library) DestroyRenderer(ren uintptr) {
	if ren != 0 {
		l.fnDestroyRenderer(ren)
	}
}

func (l *Library) RenderSetLogicalSize(ren uintptr, w, h int32) {
	l.fnRenderSetLogicalSize(ren, w, h)
}

func (l *Library) CreateRGBATexture(ren uintptr, w, h int32) (uintptr, error) {
	tex := l.fnCreateTexture(ren, PIXELFORMAT_ABGR8888, TEXTUREACCESS_STREAMING, w, h)
	if tex == 0 {
		return 0, fmt.Errorf("SDL_CreateTexture failed: %s", l.fnGetError())
	}
	return tex, nil
}

func (l *Library) DestroyTexture(tex uintptr) {
	if tex != 0 {
		l.fnDestroyTexture(tex)
	}
}

func (l *Library) PresentRGBA(ren, tex uintptr, img *image.RGBA) error {
	if img == nil || len(img.Pix) == 0 {
		return nil
	}
	ptr := uintptr(unsafe.Pointer(&img.Pix[0]))
	if l.fnUpdateTexture(tex, 0, ptr, int32(img.Stride)) != 0 {
		return fmt.Errorf("SDL_UpdateTexture failed: %s", l.fnGetError())
	}
	l.fnRenderClear(ren)
	l.fnRenderCopy(ren, tex, 0, 0)
	l.fnRenderPresent(ren)
	return nil
}

func (l *Library) PollEvent() (Event, bool) {
	var raw [64]byte
	if l.fnPollEvent(&raw[0]) == 0 {
		return Event{}, false
	}
	return decodeEvent(raw[:]), true
}

func (l *Library) WaitEventTimeout(timeoutMS int32) (Event, bool) {
	var raw [64]byte
	if l.fnWaitEventTimeout(&raw[0], timeoutMS) == 0 {
		return Event{}, false
	}
	return decodeEvent(raw[:]), true
}

// SDL2 event struct offsets on Linux amd64/arm64 (verified SDL 2.32):
// type: uint32 @ 0
// SDL_KeyboardEvent: timestamp @ 4, windowID @ 8, state @ 12, repeat @ 13, keysym.scancode @ 16, keysym.sym @ 20
// SDL_JoyHatEvent: which @ 8, hat @ 12, value @ 13
// SDL_JoyButtonEvent: which @ 8, button @ 12, state @ 13
// SDL_ControllerAxisEvent: which @ 8, axis @ 12, value (int16) @ 16
// SDL_ControllerButtonEvent: which @ 8, button @ 12, state @ 13
// SDL_ControllerDeviceEvent: which @ 8
func decodeEvent(raw []byte) Event {
	ev := Event{Type: binary.LittleEndian.Uint32(raw[0:4])}
	switch ev.Type {
	case KEYDOWN, KEYUP:
		ev.Repeat = raw[13]
		ev.Sym = int32(binary.LittleEndian.Uint32(raw[20:24]))
	case JOYHATMOTION:
		ev.Which = int32(binary.LittleEndian.Uint32(raw[8:12]))
		ev.Hat = raw[12]
		ev.Value = int16(raw[13])
	case JOYBUTTONDOWN, JOYBUTTONUP, CONTROLLERBUTTONDOWN, CONTROLLERBUTTONUP:
		ev.Which = int32(binary.LittleEndian.Uint32(raw[8:12]))
		ev.Button = raw[12]
	case CONTROLLERAXISMOTION:
		ev.Which = int32(binary.LittleEndian.Uint32(raw[8:12]))
		ev.Axis = raw[12]
		ev.Value = int16(binary.LittleEndian.Uint16(raw[16:18]))
	case CONTROLLERDEVICEADDED, CONTROLLERDEVICEREMOVED, JOYDEVICEADDED, JOYDEVICEREMOVED:
		ev.Which = int32(binary.LittleEndian.Uint32(raw[8:12]))
	}
	return ev
}

// LoadControllerDB loads SDL gamecontrollerdb.txt line-by-line via SDL_GameControllerAddMapping.
// (SDL_GameControllerAddMappingsFromFile is a C macro, not an exported symbol.)
func (l *Library) LoadControllerDB(paths ...string) int {
	loaded := 0
	for _, p := range paths {
		if p == "" {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if l.fnGameControllerAddMapping(line) >= 0 {
				loaded++
			}
		}
		_ = f.Close()
	}
	return loaded
}

func (l *Library) NumJoysticks() int32 {
	return l.fnNumJoysticks()
}

func (l *Library) IsGameController(index int32) bool {
	return l.fnIsGameController(index) != 0
}

func (l *Library) OpenGameController(index int32) uintptr {
	return l.fnGameControllerOpen(index)
}

func (l *Library) CloseGameController(gc uintptr) {
	if gc != 0 {
		l.fnGameControllerClose(gc)
	}
}

func cString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var buf []byte
	for i := uintptr(0); i < 4096; i++ {
		b := *(*byte)(unsafe.Pointer(ptr + i))
		if b == 0 {
			break
		}
		buf = append(buf, b)
	}
	return string(buf)
}

func (l *Library) GameControllerName(gc uintptr) string {
	if gc == 0 || l.fnGameControllerName == nil {
		return ""
	}
	return cString(l.fnGameControllerName(gc))
}

func (l *Library) GameControllerMapping(gc uintptr) string {
	if gc == 0 || l.fnGameControllerMapping == nil {
		return ""
	}
	ptr := l.fnGameControllerMapping(gc)
	if ptr == 0 {
		return ""
	}
	s := cString(ptr)
	if l.fnFree != nil {
		l.fnFree(ptr)
	}
	return s
}

func (l *Library) OpenJoystick(index int32) uintptr {
	return l.fnJoystickOpen(index)
}

func (l *Library) CloseJoystick(joy uintptr) {
	if joy != 0 {
		l.fnJoystickClose(joy)
	}
}

func (l *Library) JoystickGetDeviceInstanceID(index int32) int32 {
	if l.fnJoystickGetDeviceInstanceID == nil {
		return -1
	}
	return l.fnJoystickGetDeviceInstanceID(index)
}

func (l *Library) JoystickInstanceID(joy uintptr) int32 {
	if joy == 0 || l.fnJoystickInstanceID == nil {
		return -1
	}
	return l.fnJoystickInstanceID(joy)
}

func (l *Library) GameControllerInstanceID(gc uintptr) int32 {
	if gc == 0 || l.fnGameControllerGetJoystick == nil || l.fnJoystickInstanceID == nil {
		return -1
	}
	return l.fnJoystickInstanceID(l.fnGameControllerGetJoystick(gc))
}

func (l *Library) JoystickName(joy uintptr) string {
	if joy == 0 || l.fnJoystickName == nil {
		return ""
	}
	return cString(l.fnJoystickName(joy))
}

// Display holds an active SDL2 window, renderer, streaming RGBA texture, and input handles.
type Display struct {
	Lib                *Library
	Window             uintptr
	Renderer           uintptr
	Texture            uintptr
	Width              int32
	Height             int32
	Controllers        []uintptr
	ControllerIDs      []int32
	ControllerNames    []string
	ControllerMappings []string
	Joysticks          []uintptr
	JoystickIDs        []int32
	JoystickNames      []string
}

// ComputeLogicalSize picks a crisp responsive logical resolution matching the
// physical screen aspect ratio across all ROCKNIX aarch64 handhelds:
// 640x480 (4:3) -> 640x480, 720x720 (1:1) -> 540x540, 720x480 (3:2) -> 720x480,
// 1280x720 / 1920x1080 (16:9) -> 854x480.
func ComputeLogicalSize(winW, winH int) (int, int) {
	if winW <= 0 || winH <= 0 {
		return 640, 480
	}
	aspect := float64(winW) / float64(winH)
	if aspect < 1.15 {
		lh := 540
		lw := int(math.Round(float64(lh) * aspect))
		if lw < 480 {
			lw = 480
		}
		if lw > 620 {
			lw = 620
		}
		return lw, lh
	}
	lh := 480
	lw := int(math.Round(float64(lh) * aspect))
	if lw < 560 {
		lw = 560
	}
	if lw > 960 {
		lw = 960
	}
	return lw, lh
}

func OpenDisplay(title string, w, h int32, windowed bool) (*Display, error) {
	lib, err := Load()
	if err != nil {
		return nil, err
	}
	lib.SetHint("SDL_RENDER_SCALE_QUALITY", "1")
	lib.SetHint("SDL_HINT_VIDEO_ALLOW_SCREENSAVER", "0")
	lib.SetHint("SDL_JOYSTICK_ALLOW_BACKGROUND_EVENTS", "1")
	if err := lib.Init(INIT_VIDEO | INIT_JOYSTICK | INIT_GAMECONTROLLER); err != nil {
		return nil, err
	}
	lib.ShowCursor(DISABLE)

	lib.LoadControllerDB(
		os.Getenv("SDL_GAMECONTROLLERCONFIG_FILE"),
		"/storage/.config/SDL-GameControllerDB/gamecontrollerdb.txt",
	)

	win, err := lib.CreateWindow(title, w, h, windowed)
	if err != nil {
		lib.Quit()
		return nil, err
	}
	ren, err := lib.CreateRenderer(win)
	if err != nil {
		lib.DestroyWindow(win)
		lib.Quit()
		return nil, err
	}
	ww, wh := lib.GetWindowSize(win)
	lw, lh := ComputeLogicalSize(int(ww), int(wh))
	lib.RenderSetLogicalSize(ren, int32(lw), int32(lh))
	tex, err := lib.CreateRGBATexture(ren, int32(lw), int32(lh))
	if err != nil {
		lib.DestroyRenderer(ren)
		lib.DestroyWindow(win)
		lib.Quit()
		return nil, err
	}

	d := &Display{
		Lib:      lib,
		Window:   win,
		Renderer: ren,
		Texture:  tex,
		Width:    int32(lw),
		Height:   int32(lh),
	}
	d.OpenAllControllers()
	log.Printf("SDL2 display opened: window=%dx%d logical=%dx%d renderer=0x%x controllers=%d joysticks=%d",
		ww, wh, lw, lh, ren, len(d.Controllers), len(d.Joysticks))
	return d, nil
}

func (d *Display) hasControllerID(id int32) bool {
	if id < 0 {
		return false
	}
	for _, existing := range d.ControllerIDs {
		if existing == id {
			return true
		}
	}
	return false
}

func (d *Display) hasJoystickID(id int32) bool {
	if id < 0 {
		return false
	}
	for _, existing := range d.JoystickIDs {
		if existing == id {
			return true
		}
	}
	return false
}

func (d *Display) removeJoystickByID(id int32) bool {
	if id < 0 {
		return false
	}
	for i, existing := range d.JoystickIDs {
		if existing == id {
			d.Lib.CloseJoystick(d.Joysticks[i])
			d.Joysticks = append(d.Joysticks[:i], d.Joysticks[i+1:]...)
			d.JoystickIDs = append(d.JoystickIDs[:i], d.JoystickIDs[i+1:]...)
			d.JoystickNames = append(d.JoystickNames[:i], d.JoystickNames[i+1:]...)
			return true
		}
	}
	return false
}

func (d *Display) removeControllerByID(id int32) bool {
	if id < 0 {
		return false
	}
	for i, existing := range d.ControllerIDs {
		if existing == id {
			d.Lib.CloseGameController(d.Controllers[i])
			d.Controllers = append(d.Controllers[:i], d.Controllers[i+1:]...)
			d.ControllerIDs = append(d.ControllerIDs[:i], d.ControllerIDs[i+1:]...)
			d.ControllerNames = append(d.ControllerNames[:i], d.ControllerNames[i+1:]...)
			d.ControllerMappings = append(d.ControllerMappings[:i], d.ControllerMappings[i+1:]...)
			return true
		}
	}
	return false
}

func (d *Display) openControllerAt(i int32) bool {
	inst := d.Lib.JoystickGetDeviceInstanceID(i)
	if d.Lib.IsGameController(i) {
		if d.hasControllerID(inst) {
			return false
		}
		d.removeJoystickByID(inst)
		if gc := d.Lib.OpenGameController(i); gc != 0 {
			if inst < 0 {
				inst = d.Lib.GameControllerInstanceID(gc)
			}
			name := d.Lib.GameControllerName(gc)
			mapping := d.Lib.GameControllerMapping(gc)
			d.Controllers = append(d.Controllers, gc)
			d.ControllerIDs = append(d.ControllerIDs, inst)
			d.ControllerNames = append(d.ControllerNames, name)
			d.ControllerMappings = append(d.ControllerMappings, mapping)
			logMap := mapping
			if len(logMap) > 140 {
				logMap = logMap[:140] + "..."
			}
			log.Printf("SDL2 controller[%d] id=%d: name=%q mapping=%q", i, inst, name, logMap)
			return true
		}
		return false
	}
	if d.hasControllerID(inst) || d.hasJoystickID(inst) {
		return false
	}
	if j := d.Lib.OpenJoystick(i); j != 0 {
		if inst < 0 {
			inst = d.Lib.JoystickInstanceID(j)
		}
		name := d.Lib.JoystickName(j)
		d.Joysticks = append(d.Joysticks, j)
		d.JoystickIDs = append(d.JoystickIDs, inst)
		d.JoystickNames = append(d.JoystickNames, name)
		log.Printf("SDL2 joystick[%d] id=%d: name=%q (unmapped raw)", i, inst, name)
		return true
	}
	return false
}

// HandleDeviceEvent incrementally opens or closes only the affected device without
// tearing down already-open controllers (avoids SDL2 hotplug storms/state resets).
func (d *Display) HandleDeviceEvent(ev Event) bool {
	if d == nil || d.Lib == nil {
		return false
	}
	// If SDL2 instance-ID helpers are unavailable, fall back to full rescan.
	if d.Lib.fnJoystickGetDeviceInstanceID == nil || d.Lib.fnJoystickInstanceID == nil {
		d.OpenAllControllers()
		return true
	}
	switch ev.Type {
	case CONTROLLERDEVICEADDED, JOYDEVICEADDED:
		return d.openControllerAt(ev.Which)
	case CONTROLLERDEVICEREMOVED:
		if d.removeControllerByID(ev.Which) {
			log.Printf("SDL2 controller removed id=%d", ev.Which)
			return true
		}
		return false
	case JOYDEVICEREMOVED:
		changed := d.removeJoystickByID(ev.Which)
		if d.removeControllerByID(ev.Which) {
			log.Printf("SDL2 controller removed id=%d (joy event)", ev.Which)
			changed = true
		}
		return changed
	}
	return false
}

func (d *Display) OpenAllControllers() {
	d.CloseAllControllers()
	n := d.Lib.NumJoysticks()
	for i := int32(0); i < n; i++ {
		d.openControllerAt(i)
	}
}

func (d *Display) CloseAllControllers() {
	for _, gc := range d.Controllers {
		d.Lib.CloseGameController(gc)
	}
	d.Controllers = nil
	d.ControllerIDs = nil
	d.ControllerNames = nil
	d.ControllerMappings = nil
	for _, j := range d.Joysticks {
		d.Lib.CloseJoystick(j)
	}
	d.Joysticks = nil
	d.JoystickIDs = nil
	d.JoystickNames = nil
}

func (d *Display) Present(img *image.RGBA) error {
	return d.Lib.PresentRGBA(d.Renderer, d.Texture, img)
}

func (d *Display) Close() {
	if d == nil || d.Lib == nil {
		return
	}
	d.CloseAllControllers()
	d.Lib.DestroyTexture(d.Texture)
	d.Texture = 0
	d.Lib.DestroyRenderer(d.Renderer)
	d.Renderer = 0
	d.Lib.DestroyWindow(d.Window)
	d.Window = 0
	d.Lib.Quit()
}

//go:build quackdiag

// Separate entry point for CI when the host blocks OS input or capture.
// The package under test never includes this driver.
package main

/*
#ifdef __APPLE__
#include <OpenGL/gl3.h>
#else
#include <SDL3/SDL.h>
#include <SDL3/SDL_opengl.h>
#endif
*/
import "C"

import (
	"bufio"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

func main() {
	if root := os.Getenv("QUACK_GIT_EDIT"); root != "" {
		os.Exit(gitEditorMain(root))
	}
	runtime.LockOSThread()
	if err := diagnose(os.Args[len(os.Args)-1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func diagnose(root string) error {
	s, err := openSession(root)
	if err != nil {
		return err
	}
	defer s.close()
	a, err := newApp(s, "", false, false)
	if err != nil {
		return err
	}
	defer a.win.close()
	defer a.textRuns.close()
	defer a.git.stop()
	defer a.changes.stop()
	defer a.minimap.stop()
	fmt.Fprintln(os.Stderr, "Internal rendering only:", a.win.renderer)
	commands := make(chan string)
	go func() {
		defer close(commands)
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			commands <- sc.Text()
		}
	}()
	for {
		a.tick()
		a.paintFrame(time.Now())
		if a.quit && a.saving == nil {
			if a.cancel != nil {
				a.cancel()
			}
			return s.persist()
		}
		select {
		case cmd, ok := <-commands:
			if !ok {
				return nil
			}
			kind, arg, _ := strings.Cut(cmd, " ")
			switch kind {
			case "ready":
			case "key":
				parts := strings.Split(arg, "+")
				k := parts[len(parts)-1]
				if len(k) == 1 {
					k = strings.ToUpper(k)
				}
				if k == "comma" {
					k = ","
				}
				a.key(event{kind: evKey, key: k, ctrl: strings.Contains(arg, "ctrl+"), alt: strings.Contains(arg, "alt+"), shift: strings.Contains(arg, "shift+")})
			case "type":
				a.typed(arg)
			case "click":
				var x, y int
				if _, err := fmt.Sscan(arg, &x, &y); err != nil {
					return err
				}
				for _, k := range []int{evMouse, evDown, evUp} {
					a.mouse(event{kind: k, button: 1, x: x, y: y, clicks: 1})
				}
			case "capture":
				if err := a.captureFrame(filepath.Join(filepath.Dir(root), "frame.png")); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unknown diagnostic command %q", kind)
			}
			a.paint = true
			fmt.Println("ok", a.w, a.h)
		default:
			if e, ok := a.win.next(8); ok && e.kind == evQuit {
				return fmt.Errorf("window closed unexpectedly")
			}
		}
	}
}

func (a *app) captureFrame(path string) error {
	a.render()
	w := a.win
	// Repaint the back buffer after swapping. Front buffer reads are unreliable
	// on composited desktops and offscreen Mesa displays.
	w.drawBatch(w.lastFade)
	frame := image.NewRGBA(image.Rect(0, 0, w.pixelW, w.pixelH))
	C.glReadPixels(0, 0, C.GLsizei(w.pixelW), C.GLsizei(w.pixelH), C.GL_RGBA, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&frame.Pix[0]))
	for y := 0; y < w.pixelH/2; y++ {
		lo, hi := y*frame.Stride, (w.pixelH-y-1)*frame.Stride
		for x := 0; x < frame.Stride; x++ {
			frame.Pix[lo+x], frame.Pix[hi+x] = frame.Pix[hi+x], frame.Pix[lo+x]
		}
	}
	for i := 3; i < len(frame.Pix); i += 4 {
		frame.Pix[i] = 255
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, frame)
}

package ui

import (
	"bytes"
	_ "embed"
	"image/png"

	"github.com/hajimehoshi/ebiten/v2"
)

//go:embed assets/peerwall-logo.png
var peerwallLogoPNG []byte

var (
	peerwallLogoImg  *ebiten.Image
	peerwallLogoInit bool
)

func getPeerwallLogo() *ebiten.Image {
	if peerwallLogoInit {
		return peerwallLogoImg
	}
	peerwallLogoInit = true
	img, err := png.Decode(bytes.NewReader(peerwallLogoPNG))
	if err != nil {
		return nil
	}
	peerwallLogoImg = ebiten.NewImageFromImage(img)
	return peerwallLogoImg
}

func drawPeerwallLogo(dst *ebiten.Image, cx, cy, targetWidth float32) {
	logo := getPeerwallLogo()
	if logo == nil {
		return
	}
	b := logo.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	if w <= 0 || h <= 0 {
		return
	}
	scale := float64(targetWidth) / w
	sharedDrawOp.GeoM.Reset()
	sharedDrawOp.ColorScale.Reset()
	sharedDrawOp.Blend = ebiten.BlendSourceOver
	sharedDrawOp.Filter = ebiten.FilterLinear
	sharedDrawOp.GeoM.Translate(-w/2, -h/2)
	sharedDrawOp.GeoM.Scale(scale, scale)
	sharedDrawOp.GeoM.Translate(float64(cx), float64(cy))
	dst.DrawImage(logo, &sharedDrawOp)
}

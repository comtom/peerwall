package ui

import (
	"encoding/binary"
	"math"
	"math/rand"

	"github.com/hajimehoshi/ebiten/v2/audio"

	"freenet-td/internal/sim"
)

const sfxSampleRate = 44100

type SoundID int

const (
	SfxPulse SoundID = iota
	SfxFrost
	SfxMortarFire
	SfxMortarBoom
	SfxSniper
	SfxEnemyHit
	SfxEnemyKill
	SfxBossKill
	SfxEMP
	SfxTowerHit
	SfxTowerDestroy
	SfxCoreHit
	SfxBuild
	SfxUpgrade
	SfxRepair
	SfxSell
	SfxPing
	SfxReady
	SfxWaveStart
	SfxBossStart
	SfxWaveClear
	SfxGameOver
	SfxError
	sfxCount
)

const sfxPoolVoices = 2

type SFXEngine struct {
	ctx        *audio.Context
	bank       [sfxCount][]byte
	pool       [sfxCount][sfxPoolVoices]*audio.Player
	poolCursor [sfxCount]int
	lastPlayed [sfxCount]int
	cooldowns  [sfxCount]int
	volumes    [sfxCount]float64
	Muted      bool
	MasterVol  float64
}

func NewSFXEngine() *SFXEngine {
	ctx := audio.CurrentContext()
	if ctx == nil {
		ctx = audio.NewContext(sfxSampleRate)
	}

	e := &SFXEngine{
		ctx:       ctx,
		MasterVol: 0.55,
	}

	// Default volumes & anti-spam cooldowns (in 60fps render frames)
	for i := range e.volumes {
		e.volumes[i] = 0.75
		e.cooldowns[i] = 3
	}
	e.volumes[SfxPulse] = 0.42
	e.cooldowns[SfxPulse] = 4
	e.volumes[SfxFrost] = 0.55
	e.cooldowns[SfxFrost] = 8
	e.volumes[SfxMortarFire] = 0.55
	e.cooldowns[SfxMortarFire] = 6
	e.volumes[SfxMortarBoom] = 0.72
	e.cooldowns[SfxMortarBoom] = 5
	e.volumes[SfxSniper] = 0.65
	e.cooldowns[SfxSniper] = 5
	e.volumes[SfxEnemyHit] = 0.22
	e.cooldowns[SfxEnemyHit] = 5
	e.volumes[SfxEnemyKill] = 0.48
	e.cooldowns[SfxEnemyKill] = 4
	e.volumes[SfxBossKill] = 0.90
	e.cooldowns[SfxBossKill] = 15
	e.volumes[SfxEMP] = 0.68
	e.cooldowns[SfxEMP] = 10
	e.volumes[SfxTowerHit] = 0.40
	e.cooldowns[SfxTowerHit] = 6
	e.volumes[SfxTowerDestroy] = 0.80
	e.cooldowns[SfxTowerDestroy] = 8
	e.volumes[SfxCoreHit] = 0.85
	e.cooldowns[SfxCoreHit] = 10
	e.volumes[SfxBuild] = 0.62
	e.volumes[SfxUpgrade] = 0.68
	e.volumes[SfxRepair] = 0.68
	e.volumes[SfxSell] = 0.55
	e.volumes[SfxPing] = 0.60
	e.volumes[SfxReady] = 0.62
	e.volumes[SfxWaveStart] = 0.72
	e.volumes[SfxBossStart] = 0.80
	e.volumes[SfxWaveClear] = 0.78
	e.volumes[SfxGameOver] = 0.78
	e.volumes[SfxError] = 0.50

	e.synthesizeAll()
	if e.ctx != nil {
		for id := SoundID(0); id < sfxCount; id++ {
			if len(e.bank[id]) == 0 {
				continue
			}
			for v := 0; v < sfxPoolVoices; v++ {
				p := e.ctx.NewPlayerFromBytes(e.bank[id])
				p.SetVolume(e.MasterVol * e.volumes[id])
				e.pool[id][v] = p
			}
		}
	}
	return e
}

func (e *SFXEngine) Play(id SoundID, tick int) {
	if e == nil || e.Muted || e.ctx == nil || id < 0 || id >= sfxCount {
		return
	}
	if tick-e.lastPlayed[id] < e.cooldowns[id] {
		return
	}
	slot := e.poolCursor[id]
	e.poolCursor[id] = (slot + 1) % sfxPoolVoices
	p := e.pool[id][slot]
	if p == nil {
		data := e.bank[id]
		if len(data) == 0 {
			return
		}
		p = e.ctx.NewPlayerFromBytes(data)
		e.pool[id][slot] = p
	}
	e.lastPlayed[id] = tick
	p.SetVolume(e.MasterVol * e.volumes[id])
	_ = p.Rewind()
	p.Play()
}

func (e *SFXEngine) PlaySimEvents(events []sim.SimEvent, tick int) {
	for _, ev := range events {
		switch ev.Kind {
		case sim.EventTowerFire:
			switch ev.TowerKind {
			case sim.TowerPulse:
				e.Play(SfxPulse, tick)
			case sim.TowerMortar:
				e.Play(SfxMortarFire, tick)
			case sim.TowerSniper:
				e.Play(SfxSniper, tick)
			}
		case sim.EventFrost:
			e.Play(SfxFrost, tick)
		case sim.EventExplosion:
			e.Play(SfxMortarBoom, tick)
		case sim.EventHit:
			e.Play(SfxEnemyHit, tick)
		case sim.EventKill:
			if ev.EnemyKind == sim.EnemyBoss {
				e.Play(SfxBossKill, tick)
			} else {
				e.Play(SfxEnemyKill, tick)
			}
		case sim.EventEMP:
			e.Play(SfxEMP, tick)
		case sim.EventTowerHit:
			e.Play(SfxTowerHit, tick)
		case sim.EventTowerDestroy:
			e.Play(SfxTowerDestroy, tick)
		case sim.EventCoreHit:
			e.Play(SfxCoreHit, tick)
		}
	}
}

// --- Retro-Arcade Procedural Waveform Synthesis Helpers ---

func oscSine(phase float64) float64 {
	return math.Sin(2 * math.Pi * phase)
}

// Softened pulse/square wave with gentle odd-harmonic rolloff (warm arcade chiptune, never harsh)
func oscPulse(phase, duty float64) float64 {
	p := phase - math.Floor(phase)
	raw := -1.0
	if p < duty {
		raw = 1.0
	}
	// Blend slight sine warmth so it sounds polished, not buzzy
	return raw*0.72 + math.Sin(2*math.Pi*p)*0.28
}

func oscTriangle(phase float64) float64 {
	p := phase - math.Floor(phase)
	if p < 0.25 {
		return p * 4
	}
	if p < 0.75 {
		return 2 - p*4
	}
	return p*4 - 4
}

func oscSaw(phase float64) float64 {
	p := phase - math.Floor(phase)
	return 2*p - 1
}

func envAD(t, attack, dur float64, curve float64) float64 {
	if t < 0 || t >= dur {
		return 0
	}
	if attack > 0 && t < attack {
		return t / attack
	}
	rem := 1.0 - (t-attack)/(dur-attack)
	if rem < 0 {
		return 0
	}
	return math.Pow(rem, curve)
}

func renderMono(durSec float64, sampleFn func(t, dt float64) float64) []byte {
	n := int(durSec * sfxSampleRate)
	if n < 1 {
		n = 1
	}
	buf := make([]byte, n*4) // Stereo 16-bit LE PCM
	dt := 1.0 / float64(sfxSampleRate)

	// Gentle 1-pole low-pass + soft-clip limiter for warm, polished arcade sheen
	var lp float64
	for i := 0; i < n; i++ {
		t := float64(i) * dt
		s := sampleFn(t, dt)
		// Subtle warm smoothing + soft saturation
		lp = lp + 0.62*(s-lp)
		out := math.Tanh(lp * 1.15)
		// Micro fade-out on last 2ms to guarantee zero click
		if n-i < 90 {
			out *= float64(n-i) / 90.0
		}
		iv := int16(out * 29000)
		off := i * 4
		binary.LittleEndian.PutUint16(buf[off:], uint16(iv))
		binary.LittleEndian.PutUint16(buf[off+2:], uint16(iv))
	}
	return buf
}

func renderArp(notes []float64, noteDur, tail float64, waveFn func(phase float64) float64) []byte {
	total := float64(len(notes))*noteDur + tail
	phase := 0.0
	phase2 := 0.0
	return renderMono(total, func(t, dt float64) float64 {
		idx := int(t / noteDur)
		if idx >= len(notes) {
			idx = len(notes) - 1
		}
		localT := t - float64(idx)*noteDur
		freq := notes[idx]
		phase += freq * dt
		phase2 += freq * 1.005 * dt // Slight synth detune chorus!
		dur := noteDur * 1.35
		if idx == len(notes)-1 {
			dur = noteDur + tail
		}
		env := envAD(localT, 0.004, dur, 1.5)
		// Crisp fundamental + sparkling octave harmonic
		return (waveFn(phase)*0.65 + waveFn(phase2)*0.25 + oscSine(phase*2)*0.15) * env
	})
}

func (e *SFXEngine) synthesizeAll() {
	rng := rand.New(rand.NewSource(1984))
	nextNoise := func() float64 { return rng.Float64()*2 - 1 }

	// 1. Pulse laser: punchy neon pew sweep
	{
		ph := 0.0
		e.bank[SfxPulse] = renderMono(0.085, func(t, dt float64) float64 {
			freq := 260 + 1080*math.Exp(-t*38)
			ph += freq * dt
			env := envAD(t, 0.002, 0.085, 1.8)
			return (oscPulse(ph, 0.25)*0.75 + oscSine(ph*2)*0.25) * env
		})
	}

	// 2. Frost cryo pulse: shimmering icy chime + soft frosted air
	{
		p1, p2, p3, nl := 0.0, 0.0, 0.0, 0.0
		e.bank[SfxFrost] = renderMono(0.24, func(t, dt float64) float64 {
			vib := 1.0 + 0.015*math.Sin(t*55)
			p1 += 987.77 * vib * dt  // B5
			p2 += 1480.0 * vib * dt  // F#6
			p3 += 1975.5 * vib * dt  // B6
			nl = nl*0.75 + nextNoise()*0.25
			env := envAD(t, 0.008, 0.24, 1.7)
			chime := (oscTriangle(p1)*0.45 + oscSine(p2)*0.32 + oscSine(p3)*0.23) * env
			air := nl * envAD(t, 0.005, 0.14, 2.2) * 0.25
			return chime + air
		})
	}

	// 3. Mortar fire: deep arcade thump + soft cannon puff
	{
		ph, nl := 0.0, 0.0
		e.bank[SfxMortarFire] = renderMono(0.14, func(t, dt float64) float64 {
			freq := 52 + 165*math.Exp(-t*28)
			ph += freq * dt
			nl = nl*0.82 + nextNoise()*0.18
			thump := oscTriangle(ph) * envAD(t, 0.003, 0.14, 1.5) * 0.85
			puff := nl * envAD(t, 0.002, 0.07, 2.0) * 0.45
			return thump + puff
		})
	}

	// 4. Mortar explosion: retro sub-bass boom + crunchy filtered blast
	{
		ph, nl := 0.0, 0.0
		e.bank[SfxMortarBoom] = renderMono(0.32, func(t, dt float64) float64 {
			freq := 28 + 105*math.Exp(-t*14)
			ph += freq * dt
			// Retro bit-stepped noise crunch
			nl = nl*0.86 + nextNoise()*0.14
			sub := oscTriangle(ph) * envAD(t, 0.003, 0.30, 1.4) * 0.75
			blast := nl * envAD(t, 0.002, 0.28, 1.7) * 0.72
			return sub + blast
		})
	}

	// 5. Sniper railgun: high-voltage metallic crack + resonant beam tail
	{
		ph, ph2, nl := 0.0, 0.0, 0.0
		e.bank[SfxSniper] = renderMono(0.21, func(t, dt float64) float64 {
			freq := 160 + 2400*math.Exp(-t*48)
			ph += freq * dt
			ph2 += (freq * 1.503) * dt
			nl = nl*0.5 + nextNoise()*0.5
			zap := (oscPulse(ph, 0.18)*0.6 + oscSaw(ph2)*0.3) * envAD(t, 0.001, 0.21, 1.9)
			crack := nl * envAD(t, 0.001, 0.055, 2.4) * 0.7
			return zap + crack
		})
	}

	// 6. Enemy hit: crisp subtle arcade tick
	{
		ph := 0.0
		e.bank[SfxEnemyHit] = renderMono(0.032, func(t, dt float64) float64 {
			ph += (520 + 280*math.Exp(-t*90)) * dt
			return oscTriangle(ph) * envAD(t, 0.001, 0.032, 2.0) * 0.75
		})
	}

	// 7. Enemy kill: rewarding retro pop + coin sparkle
	{
		p1, p2 := 0.0, 0.0
		e.bank[SfxEnemyKill] = renderMono(0.125, func(t, dt float64) float64 {
			f1 := 360 + 680*(1-math.Exp(-t*32))
			p1 += f1 * dt
			p2 += 1318.5 * dt // E6 sparkle
			pop := oscPulse(p1, 0.35) * envAD(t, 0.002, 0.075, 1.6) * 0.6
			spark := oscSine(p2) * envAD(t-0.02, 0.002, 0.10, 1.8) * 0.45
			return pop + spark
		})
	}

	// 8. Boss kill: massive multi-wave boom + triumphant C-major arcade arpeggio
	{
		pSub, pArp, nl := 0.0, 0.0, 0.0
		arpNotes := []float64{523.25, 659.25, 783.99, 1046.50} // C5 E5 G5 C6
		e.bank[SfxBossKill] = renderMono(0.68, func(t, dt float64) float64 {
			pSub += (24 + 130*math.Exp(-t*7)) * dt
			nl = nl*0.84 + nextNoise()*0.16
			boom := (oscTriangle(pSub)*0.6 + nl*0.65) * envAD(t, 0.004, 0.48, 1.5)
			arp := 0.0
			if t > 0.12 {
				at := t - 0.12
				idx := int(at / 0.09)
				if idx >= len(arpNotes) {
					idx = len(arpNotes) - 1
				}
				pArp += arpNotes[idx] * dt
				arp = oscPulse(pArp, 0.35) * envAD(at, 0.005, 0.54, 1.4) * 0.52
			}
			return boom*0.75 + arp
		})
	}

	// 9. EMP Jam: unmistakable retro sci-fi electric warble
	{
		ph := 0.0
		e.bank[SfxEMP] = renderMono(0.26, func(t, dt float64) float64 {
			warble := 580 + 340*math.Sin(t*135) - t*900
			if warble < 140 {
				warble = 140
			}
			ph += warble * dt
			env := envAD(t, 0.004, 0.26, 1.4)
			return (oscPulse(ph, 0.22)*0.75 + oscSaw(ph*0.5)*0.25) * env
		})
	}

	// 10. Tower hit: metallic hull spark clang
	{
		ph, nl := 0.0, 0.0
		e.bank[SfxTowerHit] = renderMono(0.09, func(t, dt float64) float64 {
			ph += (240 - 110*t/0.09) * dt
			nl = nl*0.65 + nextNoise()*0.35
			return (oscSaw(ph)*0.5 + nl*0.5) * envAD(t, 0.002, 0.09, 1.9) * 0.7
		})
	}

	// 11. Tower destroyed: descending square alarm + explosion crunch
	{
		ph, nl := 0.0, 0.0
		e.bank[SfxTowerDestroy] = renderMono(0.34, func(t, dt float64) float64 {
			step := math.Floor(t*22) * 32
			freq := 460 - step
			if freq < 90 {
				freq = 90
			}
			ph += freq * dt
			nl = nl*0.84 + nextNoise()*0.16
			return (oscPulse(ph, 0.3)*0.55 + nl*0.65) * envAD(t, 0.003, 0.34, 1.5)
		})
	}

	// 12. Core breach: urgent dual-tone klaxon + heavy sub impact
	{
		ph, pSub := 0.0, 0.0
		e.bank[SfxCoreHit] = renderMono(0.30, func(t, dt float64) float64 {
			freq := 510.0
			if int(t*18)%2 == 1 {
				freq = 330.0
			}
			ph += freq * dt
			pSub += (36 + 90*math.Exp(-t*18)) * dt
			return (oscPulse(ph, 0.4)*0.6 + oscTriangle(pSub)*0.65) * envAD(t, 0.003, 0.30, 1.3)
		})
	}

	// 13. Build tower: crisp cyber place + 2-note powerup
	e.bank[SfxBuild] = renderArp([]float64{523.25, 783.99}, 0.045, 0.07, func(p float64) float64 {
		return oscPulse(p, 0.35)
	})

	// 14. Upgrade tower: sparkling 4-note level-up arpeggio
	e.bank[SfxUpgrade] = renderArp([]float64{523.25, 659.25, 783.99, 1046.50}, 0.048, 0.11, func(p float64) float64 {
		return oscPulse(p, 0.30)
	})

	// 15. Repair unit: warm emerald restoration chime
	e.bank[SfxRepair] = renderArp([]float64{659.25, 880.0, 1108.73}, 0.055, 0.11, oscTriangle)

	// 16. Sell tower: crisp coin double-clink
	e.bank[SfxSell] = renderArp([]float64{987.77, 1318.51}, 0.045, 0.08, oscTriangle)

	// 17. Map ping: tactical radar sonar ping with soft echo
	{
		ph := 0.0
		e.bank[SfxPing] = renderMono(0.24, func(t, dt float64) float64 {
			ph += 1318.5 * dt
			env := envAD(t, 0.003, 0.12, 2.0) + 0.45*envAD(t-0.09, 0.003, 0.14, 2.0)
			return (oscSine(ph)*0.75 + oscTriangle(ph*2)*0.25) * env
		})
	}

	// 18. Ready toggle: clean confirmation synth chord
	e.bank[SfxReady] = renderArp([]float64{440.0, 659.25}, 0.05, 0.09, oscTriangle)

	// 19. Wave start: punchy arcade battle sting
	e.bank[SfxWaveStart] = renderArp([]float64{440.0, 523.25, 659.25}, 0.075, 0.14, func(p float64) float64 {
		return oscPulse(p, 0.35)
	})

	// 20. Boss wave start: ominous retro warning siren
	e.bank[SfxBossStart] = renderArp([]float64{220.0, 233.08, 220.0, 196.0}, 0.10, 0.16, func(p float64) float64 {
		return oscPulse(p, 0.28)
	})

	// 21. Wave cleared: joyful 5-note arcade stage-clear fanfare!
	e.bank[SfxWaveClear] = renderArp([]float64{523.25, 659.25, 783.99, 987.77, 1046.50}, 0.068, 0.18, func(p float64) float64 {
		return oscPulse(p, 0.35)
	})

	// 22. Game Over: classic descending retro defeat cadence
	e.bank[SfxGameOver] = renderArp([]float64{392.0, 349.23, 311.13, 261.63}, 0.11, 0.22, func(p float64) float64 {
		return oscPulse(p, 0.42)
	})

	// 23. Error / blocked: short retro nope buzz
	{
		ph := 0.0
		e.bank[SfxError] = renderMono(0.095, func(t, dt float64) float64 {
			ph += (185 - 55*t/0.095) * dt
			return oscPulse(ph, 0.45) * envAD(t, 0.002, 0.095, 1.5) * 0.7
		})
	}
}

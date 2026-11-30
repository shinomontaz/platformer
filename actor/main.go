package actor

import (
	"errors"
	"math"
	"platformer/bindings"
	"platformer/common"
	"platformer/common/physics"
	"platformer/common/rand"
	"platformer/events"
	"platformer/projectiles"
	"platformer/sound"

	"platformer/activities"

	"platformer/actor/state"
	"platformer/actor/statemachine"

	"github.com/shinomontaz/pixel"
	"github.com/shinomontaz/pixel/pixelgl"
)

const (
	NOACTION = iota
	HITTED
	STRIKE
	ALERTED
)

var counter int

type Actor struct {
	id    int
	enemy *Actor // enemy
	phys  physics.Phys

	action int
	state  Stater
	states map[int]Stater

	keycombo int // sum of all actionId ( from pressed keys )/ it is unique due to actionId const definition: powers of 2

	rect pixel.Rect
	bbox pixel.Rect

	animdir        float64
	anim           common.Animater
	sprite         *pixel.Sprite
	dir            float64
	runspeed       float64
	walkspeed      float64
	grav           float64
	jumpforce      float64
	mass           float64
	isShift        bool
	isDoubleJumped bool
	isGround       bool
	isSit          bool

	sm *statemachine.Machine
	w  Worlder

	hp          int
	strength    int
	portrait    *pixel.Sprite
	sounds      map[string]soundeffect
	attackrange float64

	target pixel.Vec

	esbrs []common.EventSubscriber

	skills       []*Skill
	skillmap     map[int]int // map of keyaction sum (as ints) to skills (indices in skills list). we can do sum as unique key duw to skill id definition: powers of 2
	activeSkill  *Skill
	phrasesClass string
	score        int
	currObjs     []common.O

	//	onkill     OnKillHandler
	onkill []OnKillHandler

	onhit            OnKillHandler
	oninteract       OnInteractHandler
	iswater          bool
	iswaterresistant bool

	hurtReaction string

	homePlat pixel.Rect
	hasHome  bool
}

var loader *common.Loader

func Init(l *common.Loader) {
	loader = l
	counter = 0
}

func New(w Worlder, anim common.Animater, rect pixel.Rect, opts ...Option) *Actor {
	counter++
	a := &Actor{
		id:       counter,
		anim:     anim,
		rect:     rect,
		dir:      1,
		animdir:  1,
		grav:     w.GetGravity(),
		w:        w,
		mass:     1,
		sounds:   make(map[string]soundeffect),
		esbrs:    make([]common.EventSubscriber, 0),
		skills:   make([]*Skill, 0),
		skillmap: make(map[int]int),
		onkill:   make([]OnKillHandler, 0),
	}

	for _, opt := range opts { // skills inited here as well
		opt(a)
	}

	// we have skills list => we need a skillmap
	for idx, sk := range a.skills {
		sum := 0
		for _, actionId := range sk.Keys {
			sum += actionId
		}
		sk.KeySum = sum
		a.skillmap[sum] = idx
	}

	p := physics.New(rect,
		physics.WithGravity(a.grav),
		physics.WithMass(a.mass),
		physics.WithFriction(0),
	)
	a.phys = p

	a.initStates()

	return a
}

func (a *Actor) initStates() {
	sStand := state.New(state.STAND, a, a.anim)
	sWalk := state.New(state.WALK, a, a.anim)
	sRun := state.New(state.RUN, a, a.anim)
	sIdle := state.New(state.IDLE, a, a.anim)
	sJump := state.New(state.JUMP, a, a.anim)
	sFall := state.New(state.FALL, a, a.anim)
	sDead := state.New(state.DEAD, a, a.anim)
	sHit := state.New(state.HIT, a, a.anim)
	sInteract := state.New(state.INTERACT, a, a.anim)
	sResurrect := state.New(state.RESURRECT, a, a.anim)
	sFishing := state.New(state.FISHING, a, a.anim)
	sSwim := state.New(state.SWIM, a, a.anim)
	sTeleport := state.New(state.TELEPORT, a, a.anim)
	sSneer := state.New(state.SNEER, a, a.anim)

	a.states = map[int]Stater{
		state.STAND:     sStand,
		state.IDLE:      sIdle,
		state.WALK:      sWalk,
		state.RUN:       sRun,
		state.FALL:      sFall,
		state.JUMP:      sJump,
		state.HIT:       sHit,
		state.SNEER:     sSneer,
		state.DEAD:      sDead,
		state.INTERACT:  sInteract,
		state.RESURRECT: sResurrect,
		state.FISHING:   sFishing,
		state.SWIM:      sSwim,
		state.TELEPORT:  sTeleport,
	}

	// apply state machine
	if a.sm != nil {
		for _, st := range a.sm.GetStates() {
			if _, ok := a.states[st]; !ok {
				sState := state.New(st, a, a.anim)
				if sState == nil {
					panic("Fail to create actor state!")
				}
				a.states[st] = sState
			}
		}
	}

	a.SetState(state.STAND)
}

func (a *Actor) GetTransition(state int) statemachine.Transition {
	if a.sm != nil {
		return a.sm.GetTransition(state)
	}
	return statemachine.Transition{}
}

func (a *Actor) StepPrediction(e int, v pixel.Vec) float64 {
	if a.iswater {
		return 1
	}

	if e == events.WALK {
		v.X *= a.walkspeed / 20
	} else {
		v.X *= a.runspeed / 20
	}

	groundrate, _, _, _ := a.phys.StepPrediction(v)
	return groundrate
}

func (a *Actor) KeyAction(key pixelgl.Button) {
	a.isSit = false
	if a.state.Busy() {
		return
	}
	action := bindings.Active.GetAction(key) // get action id for this key
	a.keycombo += action

	if action == bindings.RIGHT {
		a.dir = 1
	} else if action == bindings.LEFT {
		a.dir = -1
	}

	if action == bindings.SHIFT {
		a.isShift = true
	}

	if action == bindings.UP {
		if a.isGround {
			v := a.phys.GetVel()
			v.Y = a.jumpforce * 5
			a.phys.SetVel(v)
			a.isDoubleJumped = false
		} else if !a.isDoubleJumped {
			// Double jump в воздухе
			v := a.phys.GetVel()
			v.Y = a.jumpforce * 8
			a.phys.SetVel(v)
			a.isDoubleJumped = true
			a.action = events.DOUBLEJUMP
		}
	}

	if action == bindings.DOWN && a.isGround {
		a.isSit = true
	}
}

func (a *Actor) Move(v pixel.Vec) {
	a.rect = a.rect.Moved(v)
	a.phys.Move(v)
}

func (a *Actor) GetPos() pixel.Vec {
	return a.rect.Min
}

func (a *Actor) GetRect() pixel.Rect {
	return a.rect
}

func (a *Actor) GetVel() pixel.Vec {
	return a.phys.GetVel()
}

func (a *Actor) SetVel(v pixel.Vec) {
	a.phys.SetVel(v)
}

func (a *Actor) Update(dt float64, objs []common.O) {
	a.currObjs = objs
	a.isGround = a.phys.IsGround()

	bbox := a.bbox
	if a.dir < 0 {
		w := a.rect.W()
		bbox = pixel.R(w-a.bbox.Max.X, a.bbox.Min.Y,
			w-a.bbox.Min.X, a.bbox.Max.Y)
	}
	collisionRect := pixel.R(
		a.rect.Min.X+bbox.Min.X, a.rect.Min.Y+bbox.Min.Y,
		a.rect.Min.X+bbox.Max.X, a.rect.Min.Y+bbox.Max.Y,
	)
	oldMin := collisionRect.Min
	a.phys.SetRect(collisionRect)
	a.phys.Update(dt, objs)

	if !a.hasHome && a.phys.IsGround() {
		feet := a.phys.GetRect()
		for _, o := range objs {
			pr := o.Rect()
			if math.Abs(pr.Max.Y-feet.Min.Y) < 4 && pr.Min.X <= feet.Center().X && feet.Center().X <= pr.Max.X &&
				pr.W() >= 3*feet.W() { // мелочь вроде веток площадкой не считаем
				a.homePlat, a.hasHome = pr, true
				break
			}
		}
	}

	vel := a.phys.GetVel()

	// Установка скорости движения через keycombo
	if a.keycombo&bindings.LEFT != 0 || a.keycombo&bindings.RIGHT != 0 {
		if a.state.GetId() != state.MELEEMOVE {
			target := a.dir * a.walkspeed
			if a.keycombo&bindings.SHIFT != 0 {
				target = a.dir * a.runspeed
			}
			vel.X = target
			a.phys.SetVel(vel)
		}
	} else if a.state.GetId() != state.MELEEMOVE && a.isGround {
		// Торможение
		vel.X *= 0.7
		if math.Abs(vel.X) < 1 {
			vel.X = 0
		}
		a.phys.SetVel(vel)
	}

	if a.action != events.DOUBLEJUMP {
		if math.Abs(vel.X) > a.walkspeed {
			a.action = events.RUN
		} else if math.Abs(vel.X) > 0 {
			a.action = events.WALK
		}
	}

	if idx, ok := a.skillmap[a.keycombo]; ok {
		if a.activeSkill == nil || a.activeSkill.KeySum != a.keycombo {
			a.SetSkill(a.skills[idx])
		}
		if a.activeSkill.Type == "teleport" {
			avoid := a.rect.Center()
			if a.enemy != nil {
				avoid = a.enemy.GetRect().Center()
			}
			if moved, ok := a.Blink(avoid, 2*a.rect.H()); ok {
				oldMin = oldMin.Add(moved) // сдвиг уже применён Move — не считать его второй раз
			}
			a.action = 0
		} else {
			a.action = a.activeSkill.Event
		}
	} else if a.keycombo == bindings.ENTER {
		a.action = events.INTERACT
	}

	a.state.Listen(a.action, &vel)
	a.state.Update(dt)

	newRect := a.phys.GetRect()
	delta := newRect.Min.Sub(oldMin)
	a.rect = a.rect.Moved(delta)

	a.keycombo = 0
	a.action = 0
	a.isShift = false
}

func (a *Actor) Landed() {
	a.isDoubleJumped = false
}

func (a *Actor) UpdateSpecial(dt float64, objs []common.O) {
	wasInWater := a.iswater
	a.iswater = false

	for _, o := range objs {
		if !a.rect.Intersects(o.Rect()) {
			continue
		}
		part := a.rect.Intersect(o.Rect())
		ratio := part.H() / a.rect.H()

		a.iswater = true

		if ratio == 1 && !a.iswaterresistant && a.hp > 0 {
			a.Kill()
			return
		}

		if !wasInWater && a.iswaterresistant {
			a.SetState(state.SWIM)
		}

		// Архимед + замедление
		vel := a.phys.GetVel()
		vel.Y += a.grav * (ratio + 0.1) * dt
		vel = vel.Scaled(0.92)
		// Не выплывать над поверхностью: прижимаем ПОЗИЦИЮ к waterTop.
		// Позицию AI не перезаписывает (в отличие от скорости) — клип устойчив.
		// Исключение — прыжок: vel.Y >= jumpforce*2 не прижимаем (герой выпрыгивает на берег).
		// jumpforce == 0 (рыба не умеет прыгать) — прижимаем всегда.
		waterTop := o.Rect().Max.Y
		if a.rect.Max.Y > waterTop {
			if a.jumpforce == 0 || vel.Y < a.jumpforce*2 {
				a.Move(pixel.V(0, waterTop-a.rect.Max.Y))
				if vel.Y > 0 {
					vel.Y = 0
				}
			}
		}

		a.phys.SetVel(vel)
	}

	if wasInWater && !a.iswater {
		a.state.SetWater(false)
	}
}

func (a *Actor) SetState(id int) {
	a.state = a.states[id]
	a.state.SetWaterResistant(a.iswaterresistant)
	a.state.Start()
}

func (a *Actor) GetDir() int {
	return int(a.dir)
}

func (a *Actor) SetDir(d float64) {
	a.dir = d
}

func (a *Actor) Draw(t pixel.Target) {
	if d, ok := a.state.(state.Drawer); ok {
		d.Draw(t, a.rect, a.animdir*a.dir)

		return
	}

	a.sprite = a.state.GetSprite()
	drawrect := a.rect
	a.sprite.Draw(t, pixel.IM.
		ScaledXY(pixel.ZV, pixel.V(
			drawrect.W()/a.sprite.Frame().W(),
			drawrect.H()/a.sprite.Frame().H(),
		)).
		ScaledXY(pixel.ZV, pixel.V(a.animdir*a.dir, 1)). //
		Moved(drawrect.Center()),
	)
	//	a.phys.Draw(t)
}

func (a *Actor) GetSkills() []*Skill {
	return a.skills
}

func (a *Actor) GetSkillAttr(attr string) (interface{}, error) {
	if a.activeSkill == nil {
		return "", errors.New("no active skill")
	}

	switch attr {
	case "name":
		return a.activeSkill.Name, nil
	case "ttl":
		return a.activeSkill.Ttl, nil
	case "dir":
		return a.activeSkill.Dir, nil
	case "type":
		return a.activeSkill.Type, nil
	case "min":
		return a.activeSkill.Min, nil
	case "max":
		return a.activeSkill.Max, nil
	case "speed":
		return a.activeSkill.Speed, nil
	case "cooldown":
		return a.activeSkill.Cooldown, nil
	case "trace":
		return a.activeSkill.Trace, nil
	default:
		return "", errors.New("unknown attribute")
	}
}

func (a *Actor) StrikeRect(sk *Skill, dir float64) pixel.Rect {
	w, h := sk.Hitbox.W(), sk.Hitbox.H()
	c := a.rect.Center()
	minx := c.X + sk.Hitbox.Min.X
	if dir < 0 {
		minx = c.X - sk.Hitbox.Min.X - w
	}
	miny := c.Y + sk.Hitbox.Min.Y

	return pixel.R(minx, miny, minx+w, miny+h)
}

func (a *Actor) Strike(ttl float64) {
	if a.activeSkill == nil || (a.activeSkill.Type != "melee" && a.activeSkill.Type != "meleemove" && a.activeSkill.Type != "meleejump") {
		// select one skill of type melee
		for _, s := range a.skills {
			if s.Type == "melee" || s.Type == "meleemove" || s.Type == "meleejump" {
				a.SetSkill(s)
				break
			}
		}
	}
	if a.activeSkill.Type == "melee" || a.activeSkill.Type == "meleemove" || a.activeSkill.Type == "meleejump" {
		rect := a.StrikeRect(a.activeSkill, a.dir)
		activities.AddStrike(a, rect, a.strength, a.phys.GetVel(), activities.WithTTL(ttl))
	}
}

func (a *Actor) UseSkill() {
	if a.activeSkill == nil {
		return
	}
	if a.activeSkill.Type == "spell" {
		a.w.AddSpell(a, a.target, a.activeSkill.Name, a.currObjs)
	}
	if a.activeSkill.Type == "ranged" {
		projectiles.AddProjectile(projectiles.SkillData{
			Name:     a.activeSkill.Name,
			Strength: a.activeSkill.Power,
			Pos:      a.activeSkill.Spawn,
			Ttl:      a.activeSkill.Ttl,
			Trace:    a.activeSkill.Trace,
		}, a.dir, a)
	}
}

func (a *Actor) hasSkill(name string) bool {
	for _, sk := range a.skills {
		if sk.Name == name {
			return true
		}
	}
	return false
}

func (a *Actor) SetSkill(s *Skill) {
	a.activeSkill = s
}

func (a *Actor) SetTarget(t pixel.Vec) {
	a.target = t
}

func (a *Actor) SetEnemy(en *Actor) {
	a.enemy = en
}

func (a *Actor) GetEnemy() *Actor {
	return a.enemy
}

func (a *Actor) AddSound(event string) {
	if s, ok := a.sounds[event]; ok {
		// select random sound
		i := int(math.Round(rand.Float64() * float64(len(s.List)-1)))

		if event == "idle" {
			sound.AddEffect(s.List[i], a.rect.Center())

			return
		}

		sound.AddSignal(s.List[i])
	}
}

func (a *Actor) GetHp() int {
	return a.hp
}

func (a *Actor) GetMass() float64 {
	return a.mass
}

func (a *Actor) GetHurtReaction() string {
	return a.hurtReaction
}

func (a *Actor) GetPortrait() *pixel.Sprite {
	return a.portrait
}

func (a *Actor) IsGround() bool {
	return a.phys.IsGround()
}

func (a *Actor) Inform(e int) {
	for _, s := range a.esbrs {
		s.EventAction(e)
	}
}

func (a *Actor) AddEventListener(s common.EventSubscriber) {
	a.esbrs = append(a.esbrs, s)
}

func (a *Actor) Hit(vec pixel.Vec, power int) {
	if _, ok := a.states[state.HIT]; !ok { // cannot hit unhittable
		return
	}

	if id := a.state.GetId(); id == state.ROLL || id == state.TELEPORT || id == state.HIT {
		return
	}

	// Отброс: power=0 если жертва тяжелее атакующего (вычислено в hitbox.go)
	// if a.mass/10 < float64(power) {
	// 	v := pixel.V(vec.X*5*float64(power)*a.walkspeed, a.grav*float64(power)*0.1)
	// 	a.phys.SetVel(v)
	// 	if a.onhit != nil {
	// 		a.onhit(a.rect.Center(), v)
	// 	}
	// }
	push := 50 + 300*float64(power)/a.mass
	v := pixel.V(vec.X*push, 120)
	a.phys.SetVel(v)
	if a.onhit != nil {
		a.onhit(a.rect.Center(), v)
	}

	a.hp -= power
	if a.hp <= 0 {
		a.Kill()
		return
	}
	a.SetState(state.HIT)
	a.Inform(events.HIT)
}

func (a *Actor) Kill() {
	a.hp = 0
	if a.iswater && a.states[state.DEADSUNK] != nil {
		a.SetState(state.DEADSUNK)
	} else {
		a.SetState(state.DEAD)
	}

	// a.mass = 0
	// a.phys.SetMass(a.mass)
	a.Inform(events.GAMEVENT_DIE)
	a.onkill = nil
	a.onhit = nil
	a.oninteract = nil
}

// func (a *Actor) Phrasing() {
// 	talks.AddPhrase(a.rect.Min, a.phrasesClass)
// }

func (a *Actor) OnKill() {
	if len(a.onkill) == 0 { // == nil {
		return
	}
	// create random velocity vec
	vx := 40*rand.Float64() - 20   // −20..+20
	vy := 100 + 140*rand.Float64() // +100..+240, всегда ВВЕРХ
	for _, okh := range a.onkill {
		okh(a.rect.Center(), pixel.V(vx, vy))
	}
}

func (a *Actor) SetOnKill(okh OnKillHandler) {
	//	a.onkill = okh
	a.onkill = append(a.onkill, okh)
}

func (a *Actor) Interact() {
	activities.AddInteraction(a, a.rect, 1, pixel.ZV) // owner common.Actorer, rect pixel.Rect, power int, speed pixel.Vec)
}

func (a *Actor) SetOnInteract(oih OnInteractHandler) {
	a.oninteract = oih
}

func (a *Actor) OnInteract() {
	// now only one interaction posible: phrase
	if a.oninteract == nil {
		return
	}
	//	a.oninteract()
	a.oninteract(a)
}

func (a *Actor) GetId() int {
	return a.id
}

func (a *Actor) Teleport(to pixel.Vec) {
	a.Move(to.Sub(a.rect.Center()))
	a.phys.SetVel(pixel.ZV)
	a.SetState(state.TELEPORT)
}

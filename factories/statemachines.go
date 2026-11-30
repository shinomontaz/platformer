package factories

import (
	"platformer/actor/state"
	"platformer/actor/statemachine"
	"platformer/animation"
	"platformer/config"
	"platformer/events"
)

func Machine(prof config.Profile) *statemachine.Machine {
	switch prof.Type {
	case "player":
		return newPlayer()
	default:
		return newEnemy(prof)
	}
}

func newPlayer() *statemachine.Machine {
	m := statemachine.New()
	m.Set(state.DEADSUNK, statemachine.Transition{})
	m.Set(state.MELEE, statemachine.Transition{})
	m.Set(state.MELEEMOVE, statemachine.Transition{})
	m.Set(state.FISHING, statemachine.Transition{})
	m.Set(state.ROLL, statemachine.Transition{})
	m.Set(state.SIT, statemachine.Transition{})
	m.Set(state.DOUBLEJUMP, statemachine.Transition{})

	m.Set(state.STAND, statemachine.Transition{
		List: map[int]int{
			events.MELEE:     state.MELEE,
			events.MELEEMOVE: state.MELEEMOVE,
			events.INTERACT:  state.INTERACT,
			events.SIT:       state.SIT,
		},
	})
	m.Set(state.IDLE, statemachine.Transition{
		List: map[int]int{
			events.MELEE:     state.MELEE,
			events.MELEEMOVE: state.MELEEMOVE,
			events.INTERACT:  state.INTERACT,
			events.SIT:       state.SIT,
		},
	})
	m.Set(state.WALK, statemachine.Transition{
		List: map[int]int{
			events.ROLL:      state.ROLL,
			events.MELEEMOVE: state.MELEEMOVE,
			events.INTERACT:  state.INTERACT,
		},
	})

	return &m
}

// по типу навыка — какое событие и в какое состояние
var skillTransitions = map[string][2]int{
	"melee":     {events.MELEE, state.MELEE},
	"meleedown": {events.MELEE, state.MELEE},
	"meleemove": {events.MELEEMOVE, state.MELEEMOVE},
	"ranged":    {events.RANGED, state.RANGED},
}

func newEnemy(prof config.Profile) *statemachine.Machine {
	m := statemachine.New()
	m.Set(state.SWIM, statemachine.Transition{})

	attacks := map[int]int{}
	for _, sk := range prof.Skills {
		tr, ok := skillTransitions[sk.Type]
		if !ok {
			continue
		}
		ev, st := tr[0], tr[1]
		if st == state.RANGED && animation.Get(prof.Anim).GetLen("ranged") == 0 {
			st = state.CAST // нет анимации ranged — стреляет через cast (маг)
		}
		attacks[ev] = st
		m.Set(st, statemachine.Transition{})
		if ev == events.RANGED {
			m.Set(state.SNEER, statemachine.Transition{}) // после выстрела всегда SNEER
		}
	}
	for _, sk := range prof.Skills {
		if sk.Type == "teleport" {
			m.Set(state.TELEPORT, statemachine.Transition{})
		}
	}

	for _, st := range []int{state.STAND, state.IDLE, state.WALK} {
		list := make(map[int]int, len(attacks))
		for ev, to := range attacks {
			list[ev] = to
		}
		m.Set(st, statemachine.Transition{List: list})
	}
	return &m
}

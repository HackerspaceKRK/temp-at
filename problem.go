package main

import (
	"sort"
	"time"

	"github.com/gofiber/fiber/v2"
)

type ProblemKind string

const (
	ProblemKindLostContactBatteryPoweredZigbeeDevice ProblemKind = "LostContactBatteryPoweredZigbeeDevice"
	ProblemKindLostContactMainsPoweredZigbeeDevice   ProblemKind = "LostContactMainsPoweredZigbeeDevice"
	ProblemKindLostContactPowerMeter                 ProblemKind = "LostContactPowerMeter"
)

type Problem struct {
	Kind              ProblemKind      `json:"kind"`
	VdevName          string           `json:"vdev_name"`
	RoomID            *string          `json:"room_id"`
	RoomLocalizedName *LocalizedString `json:"room_localized_name"`
	LastSeenAt        time.Time        `json:"last_seen_at"`
}

type problemCandidate struct {
	kind     ProblemKind
	vdevName string
	lastSeen *time.Time
}

func lostContactKind(dev *VirtualDevice) (kind ProblemKind, groupKey string, ok bool) {
	if dev.Type == VdevTypePowerUsage {
		return ProblemKindLostContactPowerMeter, dev.ID, true
	}
	if md, isZ2M := dev.MapperData.(*Zigbee2MQTTMapperData); isZ2M {
		if md.PowerSource == "Battery" {
			return ProblemKindLostContactBatteryPoweredZigbeeDevice, "z2m:" + md.BaseTopic, true
		}
		return ProblemKindLostContactMainsPoweredZigbeeDevice, "z2m:" + md.BaseTopic, true
	}
	return "", "", false
}

func findProblems(devices []*VirtualDevice, lastSeen map[string]time.Time, cfg *Config, now time.Time) []Problem {
	entityRoom := make(map[string]*RoomConfig)
	for i := range cfg.Rooms {
		for _, e := range cfg.Rooms[i].Entities {
			entityRoom[e.ID] = &cfg.Rooms[i]
		}
	}

	candidates := make(map[string]*problemCandidate)
	var order []string
	for _, dev := range devices {
		if dev == nil {
			continue
		}
		kind, key, ok := lostContactKind(dev)
		if !ok {
			continue
		}
		c, exists := candidates[key]
		if !exists {
			c = &problemCandidate{kind: kind, vdevName: dev.ID}
			candidates[key] = c
			order = append(order, key)
		} else if entityRoom[c.vdevName] == nil && entityRoom[dev.ID] != nil {
			// Prefer reporting a vdev that is placed in a room.
			c.vdevName = dev.ID
		}
		if t, seen := lastSeen[dev.ID]; seen && (c.lastSeen == nil || t.After(*c.lastSeen)) {
			c.lastSeen = &t
		}
	}

	problems := []Problem{}
	for _, key := range order {
		c := candidates[key]
		if c.lastSeen == nil {
			continue
		}
		silent := now.Sub(*c.lastSeen)
		if c.kind == ProblemKindLostContactPowerMeter && silent < 10*time.Minute {
			continue
		}
		if c.kind == ProblemKindLostContactMainsPoweredZigbeeDevice && silent < 4*time.Hour {
			continue
		}
		if c.kind == ProblemKindLostContactBatteryPoweredZigbeeDevice && silent < 14*time.Hour {
			continue
		}
		p := Problem{Kind: c.kind, VdevName: c.vdevName, LastSeenAt: *c.lastSeen}
		if room := entityRoom[c.vdevName]; room != nil {
			p.RoomID = &room.ID
			p.RoomLocalizedName = &room.LocalizedName
		}
		problems = append(problems, p)
	}

	sort.SliceStable(problems, func(i, j int) bool {
		if problems[i].Kind != problems[j].Kind {
			return problems[i].Kind < problems[j].Kind
		}
		return problems[i].VdevName < problems[j].VdevName
	})
	return problems
}

func handleProblems(c *fiber.Ctx) error {
	lastSeen, err := vdevHistoryRepo.GetLastSeenTimes()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
	}
	cfg := MustLoadConfig()
	c.Set("Cache-Control", "no-cache")
	return c.JSON(findProblems(vdevManager.Devices(), lastSeen, cfg, time.Now()))
}

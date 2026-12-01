package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// ESPHomeMapperData stores metadata for ESPHome virtual devices.
type ESPHomeMapperData struct {
	StateTopic   string `json:"state_topic"`
	CommandTopic string `json:"command_topic,omitempty"`
	UniqueID     string `json:"unique_id"`
}

// ESPHomeConfig represents the JSON configuration received from Home Assistant discovery.
type ESPHomeConfig struct {
	DeviceClass       string `json:"dev_cla"`
	UnitOfMeasurement string `json:"unit_of_meas"`
	StateClass        string `json:"stat_cla"`
	Name              string `json:"name"`
	StateTopic        string `json:"stat_t"`
	CommandTopic      string `json:"cmd_t"`
	AvailabilityTopic string `json:"avty_t"`
	UniqueID          string `json:"uniq_id"`
}

// ESPHomeMapper implements MQTTMapper for ESPHome devices using Home Assistant discovery topics.
type ESPHomeMapper struct {
	mu sync.RWMutex
	// devicesByStateTopic maps state topics to virtual devices.
	devicesByStateTopic map[string][]*VirtualDevice
	deviceSettings      map[string]EntityConfig
}

// NewESPHomeMapper creates a new ESPHome mapper.
func NewESPHomeMapper(deviceSettings map[string]EntityConfig) *ESPHomeMapper {
	return &ESPHomeMapper{
		devicesByStateTopic: make(map[string][]*VirtualDevice),
		deviceSettings:      deviceSettings,
	}
}

// SubscriptionTopics returns topics needed for ESPHome discovery and updates.
func (m *ESPHomeMapper) SubscriptionTopics() []string {
	return []string{
		"homeassistant/sensor/+/+/config",
		"+/sensor/+/state",
		"homeassistant/switch/+/+/config",
		"+/switch/+/state",
	}
}

// DiscoverDevicesFromMessage parses config payloads and builds virtual devices.
// Handles power sensors (homeassistant/sensor/+/+/config) and switches
// (homeassistant/switch/+/+/config), which become relays.
func (m *ESPHomeMapper) DiscoverDevicesFromMessage(topic string, payload []byte) ([]*VirtualDevice, error) {
	if !strings.HasSuffix(topic, "/config") || len(payload) == 0 {
		return nil, nil
	}
	isSensor := strings.HasPrefix(topic, "homeassistant/sensor/")
	isSwitch := strings.HasPrefix(topic, "homeassistant/switch/")
	if !isSensor && !isSwitch {
		return nil, nil
	}

	var config ESPHomeConfig
	if err := json.Unmarshal(payload, &config); err != nil {
		return nil, err
	}

	if config.UniqueID == "" || config.StateTopic == "" {
		return nil, nil
	}

	vdevID := "esphome/" + strings.TrimSuffix(config.StateTopic, "/state")
	var d *VirtualDevice
	switch {
	case isSensor:
		if config.DeviceClass != "power" {
			return nil, nil
		}
		d = &VirtualDevice{
			ID:   vdevID,
			Type: VdevTypePowerUsage,
			MapperData: &ESPHomeMapperData{
				StateTopic: config.StateTopic,
				UniqueID:   config.UniqueID,
			},
		}
	case isSwitch:
		if config.CommandTopic == "" {
			return nil, nil
		}
		d = &VirtualDevice{
			ID:   vdevID,
			Type: VdevTypeRelay,
			MapperData: &ESPHomeMapperData{
				StateTopic:   config.StateTopic,
				CommandTopic: config.CommandTopic,
				UniqueID:     config.UniqueID,
			},
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Check if already known
	existing := m.devicesByStateTopic[config.StateTopic]
	found := false
	for i, e := range existing {
		if e.ID == d.ID {
			existing[i] = d
			found = true
			break
		}
	}
	if !found {
		m.devicesByStateTopic[config.StateTopic] = append(existing, d)
	}

	return []*VirtualDevice{d}, nil
}

// UpdateDevicesFromMessage parses state updates for discovered devices.
func (m *ESPHomeMapper) UpdateDevicesFromMessage(topic string, payload []byte) ([]*VirtualDeviceUpdate, error) {
	m.mu.RLock()
	devs, ok := m.devicesByStateTopic[topic]
	m.mu.RUnlock()
	if !ok {
		return nil, nil
	}

	if len(devs) > 0 && devs[0].Type == VdevTypeRelay {
		state := strings.ToUpper(strings.TrimSpace(string(payload)))
		if state != "ON" && state != "OFF" {
			log.Printf("[esphome] unexpected switch state %q on %s", string(payload), topic)
			return nil, nil
		}
		updates := make([]*VirtualDeviceUpdate, 0, len(devs))
		for _, d := range devs {
			updates = append(updates, &VirtualDeviceUpdate{Name: d.ID, State: state})
		}
		return updates, nil
	}

	valStr := string(payload)
	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		log.Printf("[esphome] failed to parse state value %q as float: %v", valStr, err)
		return nil, nil
	}

	updates := make([]*VirtualDeviceUpdate, 0, len(devs))
	for _, d := range devs {
		finalVal := val
		if cfg, ok := m.deviceSettings[d.ID]; ok && cfg.NegateValue {
			finalVal = -val
		}
		updates = append(updates, &VirtualDeviceUpdate{
			Name:  d.ID,
			State: finalVal,
		})
	}

	return updates, nil
}

func (m *ESPHomeMapper) Control(vdev *VirtualDevice, state any, client mqtt.Client) error {
	data, ok := vdev.MapperData.(*ESPHomeMapperData)
	if !ok || data.CommandTopic == "" {
		return nil
	}
	stateStr, ok := state.(string)
	if !ok {
		return fmt.Errorf("esphome: state must be a string, got %T", state)
	}

	log.Printf("[esphome] controlling %s via topic %s: %s", vdev.ID, data.CommandTopic, stateStr)
	token := client.Publish(data.CommandTopic, 0, false, stateStr)
	if token.Wait() && token.Error() != nil {
		return token.Error()
	}
	return nil
}

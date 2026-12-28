package handlers

import (
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// =============================================================================
// Config Builders
// =============================================================================

// configBuilderFunc is a function that builds type-specific helper configuration.
type configBuilderFunc func(config, args map[string]any) error

// helperConfigBuilders maps helper types to their configuration builders.
var helperConfigBuilders = buildHelperConfigBuildersRegistry()

// buildHelperConfigBuildersRegistry returns the base configBuilderFunc
// registry, merged with per-subtype builders for the template_* subtypes
// (see helpers_template_types.go).
func buildHelperConfigBuildersRegistry() map[string]configBuilderFunc {
	m := map[string]configBuilderFunc{
		platformInputBoolean:           buildInputBooleanConfig,
		platformInputButton:            buildInputButtonConfig,
		platformInputNumber:            buildInputNumberConfig,
		platformInputText:              buildInputTextConfig,
		platformInputSelect:            buildInputSelectConfig,
		platformInputDatetime:          buildInputDatetimeConfig,
		platformCounter:                buildCounterConfig,
		platformTimer:                  buildTimerConfig,
		platformSchedule:               buildScheduleConfig,
		platformGroup:                  buildGroupConfig,
		helperTypeTemplateSensor:       buildTemplateSensorConfig,
		helperTypeTemplateBinarySensor: buildTemplateBinarySensorConfig,
		"threshold":                    buildThresholdConfig,
		"derivative":                   buildDerivativeConfig,
		"integral":                     buildIntegralConfig,
		platformUtilityMeter:           buildUtilityMeterConfig,
		platformMinMax:                 buildMinMaxConfig,
		platformStatistics:             buildStatisticsConfig,
		platformTrend:                  buildTrendConfig,
		helperTypeRandomSensor:         buildRandomSensorConfig,
		helperTypeRandomBinarySensor:   buildRandomBinarySensorConfig,
		platformFilter:                 buildFilterConfig,
		platformTod:                    buildTodConfig,
		platformGenericThermostat:      buildGenericThermostatConfig,
		platformSwitchAsX:              buildSwitchAsXConfig,
		platformGenericHygrostat:       buildGenericHygrostatConfig,
	}
	for typeName := range templateSubtypes {
		m[typeName] = buildTemplateHelperConfig(typeName)
	}
	return m
}

func buildHelperConfig(helperType, name string, args map[string]any) (map[string]any, error) {
	config := map[string]any{"name": name}
	r := newArgReader(config, args)
	r.str("icon")
	if err := r.err(); err != nil {
		return config, err
	}

	if builder, exists := helperConfigBuilders[helperType]; exists {
		return config, builder(config, args)
	}

	return config, nil
}

func buildInputBooleanConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.boolean("initial")
	return r.err()
}

func buildInputButtonConfig(_, _ map[string]any) error {
	return nil
}

func buildInputNumberConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.num("min")
	r.num("max")
	r.num("step")
	r.num("initial")
	r.str("mode")
	r.str("unit_of_measurement")
	if err := r.err(); err != nil {
		return err
	}
	if minVal, hasMin := config["min"].(float64); hasMin {
		if maxVal, hasMax := config["max"].(float64); hasMax {
			if err := ValidateRange(minVal, maxVal, "input_number"); err != nil {
				return err
			}
		}
	}
	return nil
}

func buildInputTextConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.num("min")
	r.num("max")
	r.str("mode")
	r.str("pattern")
	r.str("initial")
	return r.err()
}

func buildInputSelectConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.str("initial")
	r.strSlice("options")
	return r.err()
}

func buildInputDatetimeConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.boolean("has_date")
	r.boolean("has_time")
	r.str("initial")
	return r.err()
}

func buildCounterConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.integer("initial")
	r.integer("step")
	r.integer("minimum")
	r.integer("maximum")
	r.boolean("restore")
	if err := r.err(); err != nil {
		return err
	}
	if minVal, hasMin := config["minimum"].(int); hasMin {
		if maxVal, hasMax := config["maximum"].(int); hasMax {
			if err := ValidateRange(float64(minVal), float64(maxVal), "counter"); err != nil {
				return err
			}
		}
	}
	return nil
}

func buildTimerConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.str("duration")
	r.boolean("restore")
	return r.err()
}

func buildScheduleConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	days := []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	for _, day := range days {
		r.anySlice(day)
	}
	return r.err()
}

func buildGroupConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.boolean("all")
	r.str("group_type")
	r.anySlice("entities")
	return r.err()
}

func buildTemplateSensorConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.str("state")
	r.str("unit_of_measurement")
	r.str("state_class")
	config[homeassistant.TemplateTypeConfigKey] = "sensor"
	r.str("device_class")
	return r.err()
}

// buildTemplateBinarySensorConfig builds configuration for a template
// binary_sensor helper. delay_on/delay_off are read here as plain strings
// but reinterpreted as durations by name in internal/homeassistant's
// isDurationField - see buildDerivativeConfig's time_window comment.
func buildTemplateBinarySensorConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.str("state")
	r.str("delay_on")
	r.str("delay_off")
	config[homeassistant.TemplateTypeConfigKey] = "binary_sensor"
	r.str("device_class")
	return r.err()
}

func buildThresholdConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.num("lower")
	r.num("upper")
	r.num("hysteresis")
	r.str("device_class")
	r.strID(attrEntityID)
	return r.err()
}

// buildDerivativeConfig builds configuration for derivative helper.
// time_window is read here as a plain string but reinterpreted as a
// duration by name in internal/homeassistant's isDurationField - a new
// duration-shaped field must also be added to that list to convert
// correctly.
func buildDerivativeConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.integer("round")
	r.str("time_window")
	r.strOrClear("max_sub_interval")
	r.str("unit_time")
	r.str("unit_prefix")
	r.strID("source")
	return r.err()
}

func buildIntegralConfig(config, args map[string]any) error {
	r := newArgReader(config, args)
	r.str("method")
	r.integer("round")
	r.strOrClear("max_sub_interval")
	r.str("unit_time")
	r.str("unit_prefix")
	r.strID("source")
	return r.err()
}

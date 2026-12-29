//go:build integration

package integration

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

type TemplateSubtypesIntegrationTestSuite struct {
	HelperTestSuite
}

func TestTemplateSubtypesIntegration(t *testing.T) {
	suite.Run(t, new(TemplateSubtypesIntegrationTestSuite))
}

// templateSubtypeCase is one row of the table-driven sweep below: enough
// to create the simplest valid instance of one of the 15 new template_*
// subtypes (issue #206) through the real manage_helper tool, and enough to
// prove the entity it reports actually exists.
type templateSubtypeCase struct {
	helperType string
	domain     string
	// extraArgs supplies every field HA's CONFIG_FLOW schema requires for
	// this subtype, beyond the universal id/name/type. Action fields use a
	// harmless input_boolean.toggle action against a single shared
	// fixture entity created once for the whole suite.
	extraArgs func(actionTargetEntityID string) map[string]any
	// updateArg is one real config field (name, value) exercised on update,
	// beyond the universal "icon" field the sweep already covers. Icon is
	// applied via the Entity Registry, bypassing the Options Flow config
	// builder entirely (addTemplateConfigEntryUpdateFields,
	// resolveTemplateFieldsForDomain, and every haKey rename), so without
	// this the update path's actual field handling had zero coverage.
	// Several cases deliberately pick a renamed field (haKey != arg) -
	// exactly what AGENTS.md's "manage_helper update field docs" gotcha and
	// this suite's regression target (splitAppliedFields reporting an
	// applied rename as ignored) are about.
	updateArg func(actionTargetEntityID string) (name string, value any)
	// wantAttrs, if set, are state attributes the entity must have after the
	// update, for a template result that Home Assistant only rejects with a
	// log entry: the entity is then still available.
	wantAttrs map[string]any
}

func toggleAction(entityID string) map[string]any {
	return map[string]any{
		"action": "input_boolean.toggle",
		"target": map[string]any{"entity_id": entityID},
	}
}

var templateSubtypeCases = []templateSubtypeCase{
	{
		helperType: "template_alarm_control_panel",
		domain:     "alarm_control_panel",
		extraArgs: func(string) map[string]any {
			return map[string]any{"state": "{{ 'disarmed' }}"}
		},
		updateArg: func(string) (string, any) { return "code_arm_required", false },
	},
	{
		helperType: "template_button",
		domain:     "button",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{"press": toggleAction(actionTargetEntityID)}
		},
		updateArg: func(string) (string, any) { return "availability", "{{ true }}" },
	},
	{
		helperType: "template_cover",
		domain:     "cover",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{
				"state": "{{ 'closed' }}",
				"open":  toggleAction(actionTargetEntityID),
				"close": toggleAction(actionTargetEntityID),
			}
		},
		// "set_position" renames to "set_cover_position" - regression target
		// for the update-path haKey rename gap (AGENTS.md's "manage_helper
		// update field docs" gotcha).
		updateArg: func(actionTargetEntityID string) (string, any) {
			return "set_position", toggleAction(actionTargetEntityID)
		},
	},
	{
		helperType: "template_device_tracker",
		domain:     "device_tracker",
		extraArgs: func(string) map[string]any {
			return map[string]any{"in_zones": "{{ ['zone.home'] }}"}
		},
		updateArg: func(string) (string, any) { return "in_zones", "{{ [] }}" },
	},
	{
		helperType: "template_event",
		domain:     "event",
		extraArgs: func(string) map[string]any {
			return map[string]any{
				"event_type":  "{{ 'my_event' }}",
				"event_types": "{{ ['my_event', 'updated_event'] }}",
			}
		},
		updateArg: func(string) (string, any) { return "event_type", "{{ 'updated_event' }}" },
		wantAttrs: map[string]any{"event_type": "updated_event"},
	},
	{
		helperType: "template_fan",
		domain:     "fan",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{
				"state":    "{{ 'off' }}",
				"turn_on":  toggleAction(actionTargetEntityID),
				"turn_off": toggleAction(actionTargetEntityID),
			}
		},
		updateArg: func(string) (string, any) { return "speed_count", 5 },
	},
	{
		helperType: "template_image",
		domain:     "image",
		extraArgs: func(string) map[string]any {
			return map[string]any{"url": "{{ 'https://example.com/image.png' }}"}
		},
		updateArg: func(string) (string, any) { return "verify_ssl", false },
	},
	{
		helperType: "template_light",
		domain:     "light",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{
				"state":    "{{ 'off' }}",
				"turn_on":  toggleAction(actionTargetEntityID),
				"turn_off": toggleAction(actionTargetEntityID),
				// Home Assistant accepts "level" (updateArg) only together with it.
				"set_level": toggleAction(actionTargetEntityID),
			}
		},
		updateArg: func(string) (string, any) { return "level", "{{ 100 }}" },
	},
	{
		helperType: "template_lock",
		domain:     "lock",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{
				"state":  "{{ 'locked' }}",
				"lock":   toggleAction(actionTargetEntityID),
				"unlock": toggleAction(actionTargetEntityID),
			}
		},
		// "lock_code_format" renames to "code_format" - regression target,
		// same reason as template_cover's "set_position" above.
		updateArg: func(string) (string, any) { return "lock_code_format", "{{ 'number' }}" },
	},
	{
		helperType: "template_number",
		domain:     "number",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{
				"state":     "{{ 0 }}",
				"set_value": toggleAction(actionTargetEntityID),
			}
		},
		updateArg: func(string) (string, any) { return "step", 2 },
	},
	{
		helperType: "template_select",
		domain:     "select",
		extraArgs: func(string) map[string]any {
			return map[string]any{
				"state":            "{{ 'a' }}",
				"options_template": "{{ ['a', 'b'] }}",
			}
		},
		// "options_template" renames to "options" - regression target, same
		// reason as template_cover's "set_position" above.
		updateArg: func(string) (string, any) { return "options_template", "{{ ['a', 'b', 'c'] }}" },
	},
	{
		helperType: "template_switch",
		domain:     "switch",
		extraArgs: func(string) map[string]any {
			return map[string]any{"state": "{{ 'off' }}"}
		},
		// "state" renames to "value_template" for this subtype only -
		// regression target, same reason as template_cover's "set_position"
		// above.
		updateArg: func(string) (string, any) { return "state", "{{ 'on' }}" },
	},
	{
		helperType: "template_update",
		domain:     "update",
		extraArgs: func(string) map[string]any {
			return map[string]any{
				"installed_version": "{{ '1.0' }}",
				"latest_version":    "{{ '1.0' }}",
			}
		},
		updateArg: func(string) (string, any) { return "title", "{{ 'v2' }}" },
	},
	{
		helperType: "template_vacuum",
		domain:     "vacuum",
		extraArgs: func(actionTargetEntityID string) map[string]any {
			return map[string]any{
				"state": "{{ 'docked' }}",
				"start": toggleAction(actionTargetEntityID),
				// Home Assistant accepts these two only together, on create as well.
				"fan_speed_list": []any{"low", "high"},
				"set_fan_speed":  toggleAction(actionTargetEntityID),
			}
		},
		// "fan_speed_list" renames to "fan_speeds" - regression target,
		// same reason as template_cover's "set_position" above.
		updateArg: func(string) (string, any) { return "fan_speed_list", []any{"low", "medium", "high"} },
	},
	{
		helperType: "template_weather",
		domain:     "weather",
		extraArgs: func(string) map[string]any {
			return map[string]any{
				"condition":   "{{ 'sunny' }}",
				"humidity":    "{{ 50 }}",
				"temperature": "{{ 20 }}",
			}
		},
		updateArg: func(string) (string, any) { return "forecast_daily", "{{ [] }}" },
	},
}

// TestAllTemplateSubtypesLifecycle sweeps every one of the 15 new
// template_* helper types (issue #206) through the real manage_helper
// tool: create with the minimal field set HA's CONFIG_FLOW schema
// requires, assert the reported entity id actually resolves (the #211
// regression this generalizes), update one field through the real tool,
// assert Home Assistant could set the entity up again with it, then
// delete. template_sensor/template_binary_sensor already have their own
// dedicated suites and are not repeated here.
func (s *TemplateSubtypesIntegrationTestSuite) TestAllTemplateSubtypesLifecycle() {
	actionTargetName := GenerateTestID("tmpl_subtypes_target")
	actionTargetEntityID := BuildEntityID("input_boolean", actionTargetName)
	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": actionTargetName, "initial": false},
	})
	s.Require().NoError(err, "Failed to create shared action-target input_boolean")
	_, err = s.WaitForEntity(actionTargetEntityID, 5*time.Second)
	s.Require().NoError(err, "Shared action-target input_boolean did not appear")
	s.RegisterCleanup(func() { _ = s.Client().DeleteHelper(s.Context(), actionTargetEntityID) })

	for _, tc := range templateSubtypeCases {
		s.Run(tc.helperType, func() {
			name := GenerateTestID(tc.helperType)

			createArgs := map[string]any{
				"action": "create",
				"type":   tc.helperType,
				"id":     name,
				"name":   name,
			}
			for k, v := range tc.extraArgs(actionTargetEntityID) {
				createArgs[k] = v
			}

			result := s.CallTool("manage_helper", createArgs)
			s.Require().False(result.IsError, "manage_helper create(%s) should succeed, got: %s", tc.helperType, resultText(result))

			match := createdEntityIDPattern.FindStringSubmatch(resultText(result))
			s.Require().Len(match, 2, "could not parse reported entity id from: %s", resultText(result))
			reportedEntityID := match[1]
			wantEntityID := BuildEntityID(tc.domain, name)
			s.Equal(wantEntityID, reportedEntityID, "manage_helper should report a %s-domain entity id for %s", tc.domain, tc.helperType)

			s.RegisterCleanup(func() { _ = s.Client().DeleteHelper(s.Context(), reportedEntityID) })

			_, err := s.WaitForEntity(reportedEntityID, 5*time.Second)
			s.Require().NoError(err, "%s: reported entity id %q did not resolve to a live entity", tc.helperType, reportedEntityID)

			beforeUpdate, err := s.Client().GetState(s.Context(), reportedEntityID)
			s.Require().NoError(err, "%s: could not read the state before the update", tc.helperType)

			updateFieldName, updateFieldValue := tc.updateArg(actionTargetEntityID)
			updateArgs := map[string]any{
				"action":    "update",
				"entity_id": reportedEntityID,
				"icon":      "mdi:test",
			}
			updateArgs[updateFieldName] = updateFieldValue
			updateResult := s.CallTool("manage_helper", updateArgs)
			updateText := resultText(updateResult)
			s.Require().False(updateResult.IsError, "manage_helper update(%s) should succeed, got: %s", tc.helperType, updateText)
			// Assert the update field actually reached Home Assistant - not
			// just "icon", which is applied via the Entity Registry and
			// bypasses the Options Flow config builder entirely (see
			// updateArg's doc comment above).
			applied := parenListAfter(updateText, "(applied: ")
			ignored := parenListAfter(updateText, "(ignored - not accepted by this helper type: ")
			s.Contains(applied, updateFieldName, "manage_helper update(%s) should report %q as applied, got: %s", tc.helperType, updateFieldName, updateText)
			s.NotContains(ignored, updateFieldName, "manage_helper update(%s) should not report %q as ignored, got: %s", tc.helperType, updateFieldName, updateText)
			s.requireSetUpAgain(reportedEntityID, beforeUpdate.LastChanged)
			for attr, want := range tc.wantAttrs {
				s.requireAttribute(reportedEntityID, attr, want)
			}

			deleteResult := s.CallTool("manage_helper", map[string]any{
				"action":    "delete",
				"entity_id": reportedEntityID,
			})
			s.Require().False(deleteResult.IsError, "manage_helper delete(%s) should succeed, got: %s", tc.helperType, resultText(deleteResult))

			err = s.WaitForEntityGone(reportedEntityID, 5*time.Second)
			s.Require().NoError(err, "%s: entity %q should be deleted", tc.helperType, reportedEntityID)
		})
	}
}

// TestTemplateLightColorTemperature covers both color temperature arguments of template_light on
// whichever Home Assistant version is connected: up to 2026.11 the flow takes "temperature"
// (mireds), from 2026.12 on "temperature_kelvin". The one the version does not take must come back
// as a warning that names the other, and the one it takes must set the light's color temperature.
func (s *TemplateSubtypesIntegrationTestSuite) TestTemplateLightColorTemperature() {
	entityID, createText := s.createColorTempLight("mireds", "temperature", "{{ 250 }}") // = 4000 K
	takesKelvin := strings.Contains(createText, "WARNING")
	if takesKelvin {
		s.Contains(createText, "use temperature_kelvin", "the warning should name the argument to use instead")
	} else {
		s.requireColorTempKelvin(entityID, 4000)
	}

	updateResult := s.CallTool("manage_helper", map[string]any{
		"action":             "update",
		"entity_id":          entityID,
		"temperature_kelvin": "{{ 3000 }}",
	})
	updateText := resultText(updateResult)
	s.Require().False(updateResult.IsError, "update should succeed, got: %s", updateText)
	if !takesKelvin {
		s.Contains(updateText, "use temperature with a template in mireds")
		return
	}
	s.Contains(parenListAfter(updateText, "(applied: "), "temperature_kelvin")
	s.NotContains(updateText, "WARNING")
	s.requireColorTempKelvin(entityID, 3000)

	kelvinID, kelvinText := s.createColorTempLight("kelvin", "temperature_kelvin", "{{ 5000 }}")
	s.NotContains(kelvinText, "WARNING")
	s.requireColorTempKelvin(kelvinID, 5000)
}

// TestDeviceTrackerLocationFields checks that an update leaving a template_device_tracker with only
// one coordinate is refused, and that one coordinate is enough when the other one is stored.
func (s *TemplateSubtypesIntegrationTestSuite) TestDeviceTrackerLocationFields() {
	name := GenerateTestID("tmpl_tracker_location")
	entityID := BuildEntityID("device_tracker", name)
	s.RegisterCleanup(func() { _ = s.Client().DeleteHelper(s.Context(), entityID) })

	result := s.CallTool("manage_helper", map[string]any{
		"action": "create", "type": "template_device_tracker", "id": name, "name": name,
		"in_zones": "{{ ['zone.home'] }}",
	})
	s.Require().False(result.IsError, "create should succeed, got: %s", resultText(result))
	_, err := s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "template_device_tracker did not appear")

	update := func(fields map[string]any) (text string, isError bool) {
		args := map[string]any{"action": "update", "entity_id": entityID}
		maps.Copy(args, fields)
		result := s.CallTool("manage_helper", args)
		return resultText(result), result.IsError
	}

	text, isError := update(map[string]any{"latitude": "{{ 48.0 }}"})
	s.True(isError, "latitude alone should be refused, got: %s", text)
	s.Contains(text, "longitude is missing")

	text, isError = update(map[string]any{"latitude": "{{ 48.0 }}", "longitude": "{{ 11.0 }}"})
	s.Require().False(isError, "both coordinates should be accepted, got: %s", text)
	s.requireLatitude(entityID, 48)

	text, isError = update(map[string]any{"latitude": "{{ 49.0 }}"})
	s.Require().False(isError, "latitude should be accepted with a stored longitude, got: %s", text)
	s.requireLatitude(entityID, 49)
}

// requireSetUpAgain waits until the entity is available again after an update of its options. Home
// Assistant reloads the config entry asynchronously, so the state from before the update can still be
// there when the tool returns. A reload sets the entity to unavailable before it writes the new state,
// so a last_changed after the one from before the update shows that the reload has happened.
func (s *TemplateSubtypesIntegrationTestSuite) requireSetUpAgain(entityID string, changedBefore time.Time) {
	s.T().Helper()
	s.Require().Eventually(func() bool {
		state, err := s.Client().GetState(s.Context(), entityID)
		return err == nil && state.State != "unavailable" && state.LastChanged.After(changedBefore)
	}, 10*time.Second, 250*time.Millisecond, "%s: not available again after the update", entityID)
}

// requireAttribute waits until the entity reports the given value for a state attribute.
func (s *TemplateSubtypesIntegrationTestSuite) requireAttribute(entityID, attr string, want any) {
	s.T().Helper()
	var got any
	var gotState string
	s.Require().Eventually(func() bool {
		state, err := s.Client().GetState(s.Context(), entityID)
		if err != nil {
			return false
		}
		got, gotState = state.Attributes[attr], state.State
		return got == want
	}, 10*time.Second, 250*time.Millisecond, "%s: attribute %s did not become %v", entityID, attr, want)
	s.T().Logf("%s: state = %s, %s = %v", entityID, gotState, attr, got)
}

// requireLatitude waits until the tracker reports the given latitude, which also proves that Home
// Assistant could set up the changed config entry.
func (s *TemplateSubtypesIntegrationTestSuite) requireLatitude(entityID string, want float64) {
	s.T().Helper()
	s.Require().Eventually(func() bool {
		state, err := s.Client().GetState(s.Context(), entityID)
		return err == nil && state.Attributes["latitude"] == want
	}, 10*time.Second, 250*time.Millisecond, "%s: latitude did not become %v", entityID, want)
}

// createColorTempLight creates a template_light that is on, with one color temperature argument,
// and returns its entity id and the tool's message.
func (s *TemplateSubtypesIntegrationTestSuite) createColorTempLight(suffix, arg, tpl string) (entityID, text string) {
	s.T().Helper()
	name := GenerateTestID("tmpl_light_" + suffix)
	entityID = BuildEntityID("light", name)
	// Never executed: the test does not switch the light.
	action := toggleAction(BuildEntityID("input_boolean", name))

	// Registered before the call, so that no later failure leaves the helper behind.
	s.RegisterCleanup(func() { _ = s.Client().DeleteHelper(s.Context(), entityID) })
	result := s.CallTool("manage_helper", map[string]any{
		"action":          "create",
		"type":            "template_light",
		"id":              name,
		"name":            name,
		"state":           "{{ true }}",
		"turn_on":         action,
		"turn_off":        action,
		"set_temperature": action,
		arg:               tpl,
	})
	text = resultText(result)
	s.Require().False(result.IsError, "create should succeed, got: %s", text)
	s.Require().Contains(text, "created successfully as "+entityID)
	_, err := s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "template_light did not appear")
	return entityID, text
}

// requireColorTempKelvin waits until the light reports the given color temperature: Home Assistant
// reloads the config entry after an options change, so the new value does not appear at once.
func (s *TemplateSubtypesIntegrationTestSuite) requireColorTempKelvin(entityID string, want float64) {
	s.T().Helper()
	var got any
	s.Require().Eventually(func() bool {
		state, err := s.Client().GetState(s.Context(), entityID)
		if err != nil {
			return false
		}
		got = state.Attributes["color_temp_kelvin"]
		return got == want
	}, 10*time.Second, 250*time.Millisecond, "%s: color_temp_kelvin did not become %v", entityID, want)
	s.T().Logf("%s: color_temp_kelvin = %v", entityID, got)
}

// parenListAfter extracts the comma-separated field list manage_helper's
// update success message renders after prefix (e.g. "(applied: "), up to
// the closing ")". Returns nil if prefix isn't present - the message omits
// a section entirely when its list would be empty.
func parenListAfter(msg, prefix string) []string {
	start := strings.Index(msg, prefix)
	if start == -1 {
		return nil
	}
	start += len(prefix)
	end := strings.Index(msg[start:], ")")
	if end == -1 {
		return nil
	}
	parts := strings.Split(msg[start:start+end], ", ")
	// updateSuccessMessage renders each field name via
	// homeassistant.BoundedFieldList, which wraps every name in %q (double
	// quotes) - strip them here so callers compare against plain field
	// names, not the quoted wire format.
	for i, p := range parts {
		parts[i] = strings.Trim(p, `"`)
	}
	return parts
}

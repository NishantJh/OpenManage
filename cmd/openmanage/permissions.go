package main

import (
	"net/http"
	"sort"
)

// The one place that says which role may do what. Handlers call require(w, r, action); a
// route's rule is changed here and nowhere else. UI visibility is not a security control.
const (
	roleAdmin    = "admin"
	roleOperator = "operator"
	roleReadonly = "readonly"
)

var (
	rolesAdmin   = []string{roleAdmin}
	rolesOperate = []string{roleAdmin, roleOperator}
	rolesAll     = []string{roleAdmin, roleOperator, roleReadonly}
)

// permissions maps an action (the handler it guards, in snake case) to the roles allowed.
var permissions = map[string][]string{
	"create_api_token":                          rolesAdmin,
	"list_api_tokens":                           rolesAdmin,
	"manage_own_two_step":                       rolesAll,
	"revoke_api_token":                          rolesAdmin,
	"view_own_two_step":                         rolesAll,
	"add_calibration":                           rolesOperate,
	"adopt_shared_setting":                      rolesAdmin,
	"advance_firmware_rollout":                  rolesAdmin,
	"apply_config_change_batch":                 rolesAdmin,
	"apply_device_template":                     rolesAdmin,
	"apply_roaming_profile":                     rolesAdmin,
	"apply_secret_change":                       rolesAdmin,
	"apply_shared_settings":                     rolesAdmin,
	"apply_shared_wifi":                         rolesAdmin,
	"apply_guest_network":                       rolesAdmin,
	"apply_wifi_optimize":                       rolesAdmin,
	"apply_wifi_secret":                         rolesAdmin,
	"auto_channel_status":                       rolesAll,
	"cancel_firmware_rollout":                   rolesAdmin,
	"cancel_wifi_package_upgrade":               rolesAdmin,
	"change_shared_setting":                     rolesAdmin,
	"check_package_source_update":               rolesAdmin,
	"clear_usage":                               rolesAdmin,
	"clear_wifi_clients":                        rolesAdmin,
	"confirm_package_source":                    rolesAdmin,
	"create_bot_chat_role":                      rolesAdmin,
	"create_chat_destination":                   rolesAdmin,
	"create_device":                             rolesOperate,
	"create_firmware_hardware_qualification":    rolesAdmin,
	"create_firmware_rollout":                   rolesAdmin,
	"create_guest_pass_key":                     rolesOperate,
	"create_network_switch":                     rolesAdmin,
	"create_network_user":                       rolesAdmin,
	"create_package_source":                     rolesAdmin,
	"create_user":                               rolesAdmin,
	"delete_bot_chat_role":                      rolesAdmin,
	"delete_chat_destination":                   rolesAdmin,
	"delete_device":                             rolesAdmin,
	"delete_device_backup":                      rolesAdmin,
	"delete_floor_plan_image":                   rolesOperate,
	"delete_network_switch":                     rolesAdmin,
	"delete_package_source":                     rolesAdmin,
	"delete_plan_role":                          rolesAdmin,
	"delete_r_a_d_i_u_s_secret":                 rolesAdmin,
	"delete_shared_wifi":                        rolesAdmin,
	"device_activity":                           rolesAll,
	"diagnose_wifi_client":                      rolesAll,
	"dismiss_attention":                         rolesOperate,
	"dismiss_ipam_queue":                        rolesOperate,
	"restore_ipam_queue":                        rolesOperate,
	"download_apple_wi_fi_profile":              rolesAdmin,
	"download_device_backup":                    rolesAdmin,
	"download_r_a_d_i_u_s_c_a":                  rolesAdmin,
	"find_telegram_chats":                       rolesAdmin,
	"forget_plan_auto_change":                   rolesAdmin,
	"get_client_usage":                          rolesOperate,
	"get_config_schema":                         rolesAll,
	"get_d_h_c_p_check":                         rolesAdmin,
	"get_device_package_set":                    rolesAll,
	"get_device_usage":                          rolesOperate,
	"get_device_wiring":                         rolesAll,
	"get_firmware_inventory":                    rolesAll,
	"get_firmware_plan":                         rolesOperate,
	"get_firmware_rollout":                      rolesOperate,
	"get_firmware_rollout_qualification_status": rolesAll,
	"get_device_changes":                        rolesAll,
	"get_claim_checks":                          rolesAdmin,
	"answer_claim_check":                        rolesAdmin,
	"get_tidy_up":                               rolesAdmin,
	"answer_tidy_up":                            rolesAdmin,
	"get_firmware_settings":                     rolesAll,
	"get_firmware_stock_diff":                   rolesOperate,
	"get_guest_bot":                             rolesAdmin,
	"get_guest_pass_key":                        rolesOperate,
	"get_h_a_a_p_i":                             rolesAdmin,
	"get_home_assistant":                        rolesAdmin,
	"get_i_p_a_m_plan":                          rolesAll,
	"get_network_state":                         rolesAll,
	"get_package_reinstalls":                    rolesOperate,
	"get_r_a_d_i_u_s_status":                    rolesAdmin,
	"get_triage_run":                            rolesAdmin,
	"get_u_i_prefs":                             rolesAll,
	"get_usage":                                 rolesOperate,
	"get_wifi_optimize":                         rolesAdmin,
	"get_wifi_package_preview":                  rolesAdmin,
	"guest_pass_preview_handler":                rolesOperate,
	"guest_pass_q_r":                            rolesOperate,
	"guest_wifi_q_r":                            rolesOperate,
	"ipam_free_address_handler":                 rolesAll,
	"list_attention":                            rolesAll,
	"list_audit":                                rolesAdmin,
	"list_auto_i_p_a_m":                         rolesOperate,
	"list_bot_chat_roles":                       rolesAdmin,
	"list_chat_destinations":                    rolesOperate,
	"list_config_change_batches":                rolesAdmin,
	"list_device_backups":                       rolesAll,
	"list_device_maintenance_ops":               rolesOperate,
	"list_device_restores":                      rolesAll,
	"list_device_template_runs":                 rolesAdmin,
	"list_firmware_hardware_qualifications":     rolesAll,
	"list_firmware_releases":                    rolesOperate,
	"list_firmware_rollouts":                    rolesOperate,
	"list_firmware_upgrades":                    rolesOperate,
	"list_guest_pass_keys":                      rolesOperate,
	"list_guest_network_runs":                   rolesAdmin,
	"list_guest_wifi":                           rolesOperate,
	"list_guest_wifi_groups":                    rolesOperate,
	"list_i_p_a_m":                              rolesAll,
	"list_maintenance_ops":                      rolesOperate,
	"list_network_switches":                     rolesAll,
	"list_network_users":                        rolesAdmin,
	"list_package_installs":                     rolesOperate,
	"list_package_reinstall_batches":            rolesOperate,
	"list_package_removals":                     rolesOperate,
	"list_package_sources":                      rolesOperate,
	"list_plan_auto":                            rolesOperate,
	"list_ipam_queue":                           rolesAll,
	"list_pool_suggestions":                     rolesAll,
	"list_roaming_runs":                         rolesAdmin,
	"list_secret_changes":                       rolesAdmin,
	"list_shared_runs":                          rolesAdmin,
	"list_shared_settings":                      rolesAdmin,
	"list_shared_wifi":                          rolesAdmin,
	"list_shared_wifi_runs":                     rolesAdmin,
	"list_stale_rules":                          rolesOperate,
	"list_triage_runbooks":                      rolesAdmin,
	"list_users":                                rolesAdmin,
	"list_v_l_a_n_a_p_applies":                  rolesAdmin,
	"list_v_l_a_n_applies":                      rolesAdmin,
	"list_v_l_a_n_path_tests":                   rolesAdmin,
	"list_v_l_a_n_s_s_i_d":                      rolesAdmin,
	"list_wifi_optimize":                        rolesAdmin,
	"list_wifi_package_upgrades":                rolesOperate,
	"list_wifi_secrets":                         rolesAdmin,
	"list_wifi_shared_settings":                 rolesAdmin,
	"nrsyncd_status_handler":                    rolesOperate,
	"patch_device_port_label":                   rolesAdmin,
	"pause_firmware_rollout":                    rolesAdmin,
	"practice_dismiss":                          rolesAdmin,
	"practice_fix_preview":                      rolesAdmin,
	"practice_undo_preview":                     rolesAdmin,
	"prepare_firmware_rollout_device":           rolesAdmin,
	"preview_auto_channel":                      rolesAdmin,
	"preview_config_change_batch":               rolesAdmin,
	"preview_device_template":                   rolesAdmin,
	"preview_setup_plan":                        rolesAdmin,
	"apply_setup_plan":                          rolesAdmin,
	"list_setup_runs":                           rolesAdmin,
	"first_contact_plan":                        rolesAdmin,
	"first_contact_check":                       rolesAdmin,
	"preview_firmware_rollout":                  rolesAdmin,
	"preview_roaming_profile":                   rolesAdmin,
	"preview_secret_change":                     rolesAdmin,
	"preview_shared_settings":                   rolesAdmin,
	"preview_shared_wifi":                       rolesAdmin,
	"preview_wifi_optimize":                     rolesAdmin,
	"preview_wifi_secret":                       rolesAdmin,
	"put_auto_rule":                             rolesAdmin,
	"put_device_package_set":                    rolesAdmin,
	"put_device_wiring":                         rolesAdmin,
	"put_floor_plan":                            rolesOperate,
	"put_floor_plan_image":                      rolesOperate,
	"put_guest_bot":                             rolesAdmin,
	"put_h_a_a_p_i":                             rolesAdmin,
	"put_h_a_a_p_i_anchor":                      rolesAdmin,
	"put_h_a_a_p_i_area":                        rolesAdmin,
	"put_home_assistant":                        rolesAdmin,
	"put_i_p_a_m_note":                          rolesAdmin,
	"put_plan_auto":                             rolesAdmin,
	"put_plan_role":                             rolesAdmin,
	"put_plan_tag":                              rolesAdmin,
	"put_shared_wifi":                           rolesAdmin,
	"put_stale_rule":                            rolesAdmin,
	"put_u_i_prefs":                             rolesAll,
	"rearm_auto_change":                         rolesAdmin,
	"release_template_backup":                   rolesAdmin,
	"remove_device_package":                     rolesAdmin,
	"remove_guest_pass_key":                     rolesOperate,
	"reset_calibration":                         rolesOperate,
	"reset_network_user_password":               rolesAdmin,
	"reset_user_password":                       rolesAdmin,
	"restore_attention":                         rolesOperate,
	"restore_device_package_set_revision":       rolesAdmin,
	"resume_firmware_rollout":                   rolesAdmin,
	"revert_auto_channel":                       rolesAdmin,
	"rotate_r_a_d_i_u_s_secret":                 rolesAdmin,
	"run_maintenance_op":                        rolesOperate,
	"run_v_l_a_n_path_test":                     rolesAdmin,
	"send_guest_pass_q_r":                       rolesOperate,
	"send_guest_wifi_q_r":                       rolesOperate,
	"set_wifi_absent":                           rolesAdmin,
	"shared_settings_drift":                     rolesAdmin,
	"shared_wifi_drift":                         rolesAdmin,
	"start_firmware_rollout":                    rolesAdmin,
	"start_triage_run":                          rolesAdmin,
	"start_v_l_a_n_a_p_apply":                   rolesAdmin,
	"start_v_l_a_n_apply":                       rolesAdmin,
	"start_v_l_a_n_s_s_i_d":                     rolesAdmin,
	"start_wifi_package_upgrade":                rolesAdmin,
	"sync_h_a_a_p_i":                            rolesAdmin,
	"test_home_assistant":                       rolesAdmin,
	"undo_auto_change":                          rolesAdmin,
	"undo_batch_preview":                        rolesAdmin,
	"undo_roaming_profile":                      rolesAdmin,
	"undo_shared_settings":                      rolesAdmin,
	"undo_wifi_optimize":                        rolesAdmin,
	"update_auto_channel":                       rolesAdmin,
	"update_chat_destination":                   rolesAdmin,
	"update_device_role":                        rolesOperate,
	"update_firmware_settings":                  rolesAdmin,
	"update_monitoring_settings":                rolesAdmin,
	"update_network_switch":                     rolesAdmin,
	"update_network_user":                       rolesAdmin,
	"update_r_a_d_i_u_s_settings":               rolesAdmin,
	"set_wifi_roaming_excluded":                 rolesAdmin,
	"update_user":                               rolesAdmin,
	"update_wifi_client":                        rolesOperate,
	"wifi_advisor_radio_plan":                   rolesAdmin,
	"wifi_coverage":                             rolesAll,
	"wifi_roaming_excluded":                     rolesOperate,
	"wifi_roaming_learned":                      rolesOperate,
	"get_wifi_usteer":                           rolesAll,
	"put_wifi_usteer":                           rolesAdmin,
	"setup_wifi_usteer":                         rolesAdmin,
	"apply_wifi_usteer_tune":                    rolesAdmin,
	"undo_wifi_usteer_tune":                     rolesAdmin,
	"get_wifi_schedules":                        rolesAll,
	"put_wifi_schedule":                         rolesAdmin,
	"delete_wifi_schedule":                      rolesAdmin,
	"apply_wifi_schedule":                       rolesAdmin,
	"pause_wifi_schedule":                       rolesAdmin,
	"resume_wifi_schedule":                      rolesAdmin,
	"preview_wifi_smarthome":                    rolesAdmin,
	"apply_wifi_smarthome":                      rolesAdmin,
	"get_device_watchcat":                       rolesAdmin,
	"preview_device_watchcat":                   rolesAdmin,
	"apply_device_watchcat":                     rolesAdmin,
	"undo_device_watchcat":                      rolesAdmin,
	"get_device_igmp_snooping":                  rolesAdmin,
	"preview_device_igmp_snooping":              rolesAdmin,
	"apply_device_igmp_snooping":                rolesAdmin,
	"undo_device_igmp_snooping":                 rolesAdmin,
	"wifi_score":                                rolesOperate,
	// Rules inside handlers that are not a route's gate (visibility, rollout membership).
	"acknowledge_rollout_result":  rolesAdmin,
	"edit_settings_fields":        rolesAdmin,
	"flash_rollout_device":        rolesAdmin,
	"ipam_see_macs":               rolesAdmin,
	"ipam_see_names":              rolesOperate,
	"run_admin_maintenance":       rolesAdmin,
	"see_pending_package_sources": rolesAdmin,
	"bootstrap_probe":             rolesAdmin,
	"bootstrap_device":            rolesAdmin,
	"enroll_device":               rolesAdmin,
}

// canDo reports whether role may perform action. An unknown action is refused.
func canDo(role, action string) bool {
	for _, allowed := range permissions[action] {
		if allowed == role {
			return true
		}
	}
	return false
}

// actionsFor lists, sorted, every action the role may do. The web UI uses it to show or hide
// controls; the server still checks every request with require.
func actionsFor(role string) []string {
	out := []string{}
	for action := range permissions {
		if canDo(role, action) {
			out = append(out, action)
		}
	}
	sort.Strings(out)
	return out
}

// require enforces authorization at the API boundary: 401 with no user, 403 when the role
// may not do the action (including an action missing from the table).
func require(w http.ResponseWriter, r *http.Request, action string) bool {
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return false
	}
	if !canDo(user.Role, action) {
		writeError(w, http.StatusForbidden, "insufficient role for this action")
		return false
	}
	return true
}

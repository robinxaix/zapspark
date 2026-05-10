package admin

import (
	"net/http"

	"github.com/bytedance/sonic"
	"github.com/go-chi/chi/v5"
)

// RegisterRoutes registers all admin routes on a chi router.
func (s *AdminService) RegisterRoutes(r chi.Router) {
	r.Route("/admin", func(r chi.Router) {
		// API Keys
		r.Route("/keys", func(r chi.Router) {
			r.Get("/", s.handleListKeys)
			r.Post("/", s.handleCreateKey)
			r.Delete("/{keyId}", s.handleRevokeKey)
		})

		// Teams
		r.Route("/teams", func(r chi.Router) {
			r.Get("/", s.handleListTeams)
			r.Post("/", s.handleCreateTeam)
			r.Get("/{teamId}", s.handleGetTeam)
			r.Put("/{teamId}", s.handleUpdateTeam)
			r.Delete("/{teamId}", s.handleDeleteTeam)
		})

		// System Stats
		r.Get("/stats", s.handleGetStats)
		r.Get("/panel", s.handlePanel)
	})
}

// writeJSON sends a JSON response.
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	sonic.ConfigDefault.NewEncoder(w).Encode(data)
}

// writeError sends a JSON error response.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]interface{}{
		"success": false,
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// ============================================================================
// Team Handlers
// ============================================================================

func (s *AdminService) handleListTeams(w http.ResponseWriter, r *http.Request) {
	teams, err := s.ListTeams(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_teams_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"teams": teams,
			"total": len(teams),
		},
	})
}

type createTeamReq struct {
	Name           string `json:"name"`
	Plan           string `json:"plan"`
	CreditsBalance int64  `json:"credits_balance"`
}

func (s *AdminService) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req createTeamReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}
	if req.Plan == "" {
		req.Plan = "free"
	}

	team, err := s.CreateTeam(r.Context(), req.Name, req.Plan, req.CreditsBalance)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create_team_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"data":    team,
	})
}

func (s *AdminService) handleGetTeam(w http.ResponseWriter, r *http.Request) {
	teamID := chi.URLParam(r, "teamId")
	team, err := s.GetTeam(r.Context(), teamID)
	if err != nil {
		writeError(w, http.StatusNotFound, "team_not_found", err.Error())
		return
	}

	// Include keys for the team
	keys, _ := s.ListKeys(r.Context(), teamID)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"team": team,
			"keys": keys,
		},
	})
}

type updateTeamReq struct {
	Plan           string `json:"plan"`
	CreditsBalance *int64 `json:"credits_balance"`
}

func (s *AdminService) handleUpdateTeam(w http.ResponseWriter, r *http.Request) {
	teamID := chi.URLParam(r, "teamId")
	var req updateTeamReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	team, err := s.UpdateTeam(r.Context(), teamID, req.Plan, req.CreditsBalance)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update_team_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    team,
	})
}

func (s *AdminService) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	teamID := chi.URLParam(r, "teamId")
	if err := s.DeleteTeam(r.Context(), teamID); err != nil {
		writeError(w, http.StatusInternalServerError, "delete_team_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Team deleted",
	})
}

// ============================================================================
// API Key Handlers
// ============================================================================

type createKeyReq struct {
	Name   string `json:"name"`
	TeamID string `json:"team_id"`
	Role   string `json:"role"`
}

func (s *AdminService) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var req createKeyReq
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.TeamID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "team_id is required")
		return
	}
	if req.Role == "" {
		req.Role = "user"
	}

	key, fullKey, err := s.CreateKey(r.Context(), req.TeamID, req.Name, req.Role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create_key_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"id":         key.ID,
			"team_id":    key.TeamID,
			"name":       key.Name,
			"role":       key.Role,
			"key":        fullKey,
			"created_at": key.CreatedAt,
		},
	})
}

func (s *AdminService) handleListKeys(w http.ResponseWriter, r *http.Request) {
	// Support both query param and path-based lookups
	teamID := r.URL.Query().Get("team_id")

	var keys []KeyInfo
	var err error

	if teamID != "" {
		keys, err = s.ListKeys(r.Context(), teamID)
	} else {
		keys, err = s.ListAllKeys(r.Context())
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_keys_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"keys":  keys,
			"total": len(keys),
		},
	})
}

func (s *AdminService) handleRevokeKey(w http.ResponseWriter, r *http.Request) {
	keyID := chi.URLParam(r, "keyId")
	if err := s.RevokeKey(r.Context(), keyID); err != nil {
		writeError(w, http.StatusInternalServerError, "revoke_key_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Key revoked",
	})
}

// ============================================================================
// Stats Handler
// ============================================================================

func (s *AdminService) handleGetStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.GetStats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stats_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"data":    stats,
	})
}

// ============================================================================
// Admin Panel
// ============================================================================

func (s *AdminService) handlePanel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(adminPanelHTML))
}

// adminPanelHTML is the embedded admin dashboard UI.
const adminPanelHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>ZapSpark Admin</title>
<style>
  * { margin: 0; padding: 0; box-sizing: border-box; }
  body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; background: #0f1117; color: #e1e4e8; }
  .header { background: #161b22; border-bottom: 1px solid #30363d; padding: 16px 24px; display: flex; justify-content: space-between; align-items: center; }
  .header h1 { font-size: 20px; color: #58a6ff; }
  .header .sub { font-size: 13px; color: #8b949e; }
  .container { max-width: 1200px; margin: 0 auto; padding: 24px; }
  .stats { display: grid; grid-template-columns: repeat(5, 1fr); gap: 16px; margin-bottom: 24px; }
  .stat-card { background: #161b22; border: 1px solid #30363d; border-radius: 8px; padding: 20px; text-align: center; }
  .stat-card .value { font-size: 28px; font-weight: 700; color: #58a6ff; }
  .stat-card .label { font-size: 12px; color: #8b949e; margin-top: 4px; text-transform: uppercase; }
  .tabs { display: flex; gap: 8px; margin-bottom: 20px; border-bottom: 1px solid #30363d; padding-bottom: 12px; }
  .tab { padding: 8px 16px; border: none; background: transparent; color: #8b949e; cursor: pointer; border-radius: 6px; font-size: 14px; transition: all .2s; }
  .tab.active { background: #1f6feb22; color: #58a6ff; }
  .tab:hover { color: #e1e4e8; }
  .panel { background: #161b22; border: 1px solid #30363d; border-radius: 8px; overflow: hidden; }
  .panel-header { padding: 16px 20px; border-bottom: 1px solid #30363d; display: flex; justify-content: space-between; align-items: center; }
  .panel-header h2 { font-size: 16px; }
  table { width: 100%; border-collapse: collapse; }
  th, td { padding: 12px 20px; text-align: left; border-bottom: 1px solid #21262d; }
  th { font-size: 12px; color: #8b949e; text-transform: uppercase; font-weight: 600; }
  td { font-size: 14px; }
  .badge { display: inline-block; padding: 2px 8px; border-radius: 12px; font-size: 12px; font-weight: 500; }
  .badge-free { background: #30363d; color: #8b949e; }
  .badge-starter { background: #1f6feb22; color: #58a6ff; }
  .badge-pro { background: #6e40c922; color: #ab7df8; }
  .badge-enterprise { background: #23863622; color: #3fb950; }
  .badge-admin { background: #d2992222; color: #d29922; }
  .btn { padding: 8px 16px; border: 1px solid #30363d; background: #21262d; color: #e1e4e8; border-radius: 6px; cursor: pointer; font-size: 13px; transition: all .2s; }
  .btn:hover { background: #30363d; }
  .btn-primary { background: #238636; border-color: #238636; color: #fff; }
  .btn-primary:hover { background: #2ea043; }
  .btn-danger { background: #da3633; border-color: #da3633; color: #fff; }
  .btn-danger:hover { background: #f85149; }
  .empty { padding: 40px; text-align: center; color: #8b949e; }
  .modal { display: none; position: fixed; inset: 0; background: rgba(0,0,0,.6); align-items: center; justify-content: center; z-index: 100; }
  .modal.active { display: flex; }
  .modal-content { background: #161b22; border: 1px solid #30363d; border-radius: 12px; padding: 24px; width: 90%; max-width: 480px; }
  .modal-content h3 { margin-bottom: 16px; }
  .form-group { margin-bottom: 16px; }
  .form-group label { display: block; font-size: 13px; color: #8b949e; margin-bottom: 6px; }
  .form-group input, .form-group select { width: 100%; padding: 8px 12px; background: #0d1117; border: 1px solid #30363d; border-radius: 6px; color: #e1e4e8; font-size: 14px; }
  .form-actions { display: flex; gap: 8px; justify-content: flex-end; margin-top: 20px; }
  .key-display { background: #0d1117; border: 1px solid #238636; border-radius: 6px; padding: 12px; font-family: monospace; font-size: 14px; word-break: break-all; margin: 12px 0; color: #3fb950; }
  .toast { position: fixed; top: 20px; right: 20px; background: #238636; color: #fff; padding: 12px 20px; border-radius: 8px; font-size: 14px; z-index: 200; opacity: 0; transform: translateY(-10px); transition: all .3s; }
  .toast.show { opacity: 1; transform: translateY(0); }
  .toast.error { background: #da3633; }
</style>
</head>
<body>
<div class="header">
  <div><h1>⚡ ZapSpark <span class="sub">Admin</span></h1></div>
  <div><small id="apiStatus">Connecting...</small></div>
</div>

<div class="container">
  <div class="stats" id="stats"></div>

  <div class="tabs">
    <button class="tab active" onclick="switchTab('teams')">Teams</button>
    <button class="tab" onclick="switchTab('keys')">API Keys</button>
  </div>

  <div class="panel">
    <div class="panel-header" id="panelHeader"></div>
    <div id="panelBody"></div>
  </div>
</div>

<!-- Create Team Modal -->
<div class="modal" id="createTeamModal">
  <div class="modal-content">
    <h3>Create Team</h3>
    <div class="form-group"><label>Team Name</label><input id="newTeamName" placeholder="e.g. My Project"></div>
    <div class="form-group"><label>Plan</label>
      <select id="newTeamPlan">
        <option value="free">Free</option>
        <option value="starter">Starter</option>
        <option value="pro">Pro</option>
        <option value="enterprise">Enterprise</option>
      </select>
    </div>
    <div class="form-group"><label>Credits</label><input id="newTeamCredits" type="number" value="100"></div>
    <div class="form-actions">
      <button class="btn" onclick="closeModal('createTeamModal')">Cancel</button>
      <button class="btn btn-primary" onclick="createTeam()">Create</button>
    </div>
  </div>
</div>

<!-- Create Key Modal -->
<div class="modal" id="createKeyModal">
  <div class="modal-content">
    <h3>Create API Key</h3>
    <div class="form-group"><label>Key Name</label><input id="newKeyName" placeholder="e.g. Production Key"></div>
    <div class="form-group"><label>Team</label><select id="newKeyTeam"></select></div>
    <div class="form-group"><label>Role</label>
      <select id="newKeyRole">
        <option value="user">User</option>
        <option value="admin">Admin</option>
      </select>
    </div>
    <div class="form-actions">
      <button class="btn" onclick="closeModal('createKeyModal')">Cancel</button>
      <button class="btn btn-primary" onclick="createKey()">Create</button>
    </div>
  </div>
</div>

<!-- Key Result Modal -->
<div class="modal" id="keyResultModal">
  <div class="modal-content">
    <h3>🔑 API Key Created</h3>
    <p style="color:#8b949e;font-size:13px;margin-bottom:8px;">Copy this key now — it won't be shown again!</p>
    <div class="key-display" id="keyResult"></div>
    <div class="form-actions">
      <button class="btn btn-primary" onclick="copyKey();closeModal('keyResultModal')">Copy & Close</button>
    </div>
  </div>
</div>

<!-- Edit Team Modal -->
<div class="modal" id="editTeamModal">
  <div class="modal-content">
    <h3>Edit Team</h3>
    <input type="hidden" id="editTeamId">
    <div class="form-group"><label>Plan</label>
      <select id="editTeamPlan">
        <option value="free">Free</option>
        <option value="starter">Starter</option>
        <option value="pro">Pro</option>
        <option value="enterprise">Enterprise</option>
      </select>
    </div>
    <div class="form-group"><label>Credits</label><input id="editTeamCredits" type="number"></div>
    <div class="form-actions">
      <button class="btn" onclick="closeModal('editTeamModal')">Cancel</button>
      <button class="btn btn-primary" onclick="updateTeam()">Save</button>
    </div>
  </div>
</div>

<div class="toast" id="toast"></div>

<script>
const API = window.location.pathname.replace('/panel', '');

function showToast(msg, isError) {
  const t = document.getElementById('toast');
  t.textContent = msg;
  t.className = 'toast ' + (isError ? 'error' : '') + ' show';
  setTimeout(() => t.className = 'toast', 3000);
}

async function fetchJSON(url, opts) {
  const resp = await fetch(url, { headers: { 'Content-Type': 'application/json' }, ...opts });
  if (!resp.ok) throw new Error(resp.status + ' ' + (await resp.text()));
  return resp.json();
}

// Load stats
async function loadStats() {
  try {
    const d = await fetchJSON(API + '/admin/stats');
    if (d.success) {
      document.getElementById('apiStatus').textContent = 'Connected';
      document.getElementById('apiStatus').style.color = '#3fb950';
      const s = d.data;
      document.getElementById('stats').innerHTML =
        '<div class="stat-card"><div class="value">' + s.total_teams + '</div><div class="label">Teams</div></div>' +
        '<div class="stat-card"><div class="value">' + s.total_keys + '</div><div class="label">API Keys</div></div>' +
        '<div class="stat-card"><div class="value">' + s.total_jobs + '</div><div class="label">Total Jobs</div></div>' +
        '<div class="stat-card"><div class="value">' + s.active_jobs + '</div><div class="label">Active Jobs</div></div>' +
        '<div class="stat-card"><div class="value">' + s.jobs_today + '</div><div class="label">Jobs Today</div></div>';
    }
  } catch(e) {
    document.getElementById('apiStatus').textContent = 'Error: ' + e.message;
    document.getElementById('apiStatus').style.color = '#f85149';
  }
}

let currentTab = 'teams';

function switchTab(tab) {
  currentTab = tab;
  document.querySelectorAll('.tab').forEach(t => t.classList.remove('active'));
  event.target.classList.add('active');
  if (tab === 'teams') loadTeams();
  else loadKeys();
}

function loadTeams() {
  fetchJSON(API + '/admin/teams').then(d => {
    if (!d.success) return;
    document.getElementById('panelHeader').innerHTML =
      '<h2>Teams</h2><button class="btn btn-primary" onclick="openModal(\'createTeamModal\')">+ New Team</button>';
    if (d.data.teams.length === 0) {
      document.getElementById('panelBody').innerHTML = '<div class="empty">No teams yet. Create one!</div>';
      return;
    }
    document.getElementById('panelBody').innerHTML =
      '<table><thead><tr><th>Name</th><th>Plan</th><th>Credits</th><th>Created</th><th>Actions</th></tr></thead><tbody>' +
      d.data.teams.map(t => '<tr>' +
        '<td>' + esc(t.name) + '</td>' +
        '<td><span class="badge badge-' + t.plan + '">' + t.plan + '</span></td>' +
        '<td>' + t.credits_balance.toLocaleString() + '</td>' +
        '<td>' + new Date(t.created_at).toLocaleDateString() + '</td>' +
        '<td>' +
        '<button class="btn" onclick="editTeam(\'' + t.id + '\',\'' + t.plan + '\',' + t.credits_balance + ')">Edit</button> ' +
        '<button class="btn btn-danger" onclick="deleteTeam(\'' + t.id + '\')">Delete</button>' +
        '</td></tr>').join('') + '</tbody></table>';
  }).catch(e => showToast('Failed to load teams: ' + e.message, true));
}

function loadKeys() {
  fetchJSON(API + '/admin/keys').then(d => {
    if (!d.success) return;
    document.getElementById('panelHeader').innerHTML =
      '<h2>API Keys</h2><button class="btn btn-primary" onclick="openCreateKeyModal()">+ New Key</button>';
    if (d.data.keys.length === 0) {
      document.getElementById('panelBody').innerHTML = '<div class="empty">No keys yet.</div>';
      return;
    }
    document.getElementById('panelBody').innerHTML =
      '<table><thead><tr><th>Name</th><th>Team</th><th>Role</th><th>Created</th><th>Last Used</th><th>Actions</th></tr></thead><tbody>' +
      d.data.keys.map(k => '<tr>' +
        '<td>' + esc(k.name || '—') + '</td>' +
        '<td><code style="font-size:12px">' + k.team_id.substring(0,8) + '...</code></td>' +
        '<td><span class="badge ' + (k.role === 'admin' ? 'badge-admin' : '') + '">' + k.role + '</span></td>' +
        '<td>' + new Date(k.created_at).toLocaleDateString() + '</td>' +
        '<td>' + (k.last_used_at ? new Date(k.last_used_at).toLocaleString() : 'Never') + '</td>' +
        '<td><button class="btn btn-danger" onclick="revokeKey(\'' + k.id + '\')">Revoke</button></td>' +
        '</tr>').join('') + '</tbody></table>';
  }).catch(e => showToast('Failed to load keys: ' + e.message, true));
}

function createTeam() {
  const body = JSON.stringify({
    name: document.getElementById('newTeamName').value,
    plan: document.getElementById('newTeamPlan').value,
    credits_balance: parseInt(document.getElementById('newTeamCredits').value) || 0
  });
  fetchJSON(API + '/admin/teams', { method: 'POST', body }).then(d => {
    closeModal('createTeamModal');
    showToast('Team created!');
    loadTeams();
    loadStats();
  }).catch(e => showToast('Error: ' + e.message, true));
}

function editTeam(id, plan, credits) {
  document.getElementById('editTeamId').value = id;
  document.getElementById('editTeamPlan').value = plan;
  document.getElementById('editTeamCredits').value = credits;
  openModal('editTeamModal');
}

function updateTeam() {
  const id = document.getElementById('editTeamId').value;
  const body = JSON.stringify({
    plan: document.getElementById('editTeamPlan').value,
    credits_balance: parseInt(document.getElementById('editTeamCredits').value) || 0
  });
  fetchJSON(API + '/admin/teams/' + id, { method: 'PUT', body }).then(d => {
    closeModal('editTeamModal');
    showToast('Team updated!');
    loadTeams();
  }).catch(e => showToast('Error: ' + e.message, true));
}

function deleteTeam(id) {
  if (!confirm('Delete this team and ALL its data? This cannot be undone.')) return;
  fetchJSON(API + '/admin/teams/' + id, { method: 'DELETE' }).then(d => {
    showToast('Team deleted!');
    loadTeams();
    loadStats();
  }).catch(e => showToast('Error: ' + e.message, true));
}

async function openCreateKeyModal() {
  // Load teams for the dropdown
  try {
    const d = await fetchJSON(API + '/admin/teams');
    if (d.success) {
      document.getElementById('newKeyTeam').innerHTML =
        d.data.teams.map(t => '<option value="' + t.id + '">' + esc(t.name) + '</option>').join('');
    }
  } catch(e) {}
  openModal('createKeyModal');
}

function createKey() {
  const body = JSON.stringify({
    team_id: document.getElementById('newKeyTeam').value,
    name: document.getElementById('newKeyName').value,
    role: document.getElementById('newKeyRole').value
  });
  fetchJSON(API + '/admin/keys', { method: 'POST', body }).then(d => {
    closeModal('createKeyModal');
    document.getElementById('keyResult').textContent = d.data.key;
    openModal('keyResultModal');
    loadKeys();
    loadStats();
  }).catch(e => showToast('Error: ' + e.message, true));
}

function revokeKey(id) {
  if (!confirm('Revoke this API key? It will stop working immediately.')) return;
  fetchJSON(API + '/admin/keys/' + id, { method: 'DELETE' }).then(d => {
    showToast('Key revoked!');
    loadKeys();
    loadStats();
  }).catch(e => showToast('Error: ' + e.message, true));
}

function copyKey() {
  navigator.clipboard.writeText(document.getElementById('keyResult').textContent);
  showToast('Copied to clipboard!');
}

function openModal(id) { document.getElementById(id).classList.add('active'); }
function closeModal(id) { document.getElementById(id).classList.remove('active'); }
function esc(s) { return s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;'); }

// Init
loadStats();
loadTeams();
setInterval(loadStats, 30000);
</script>
</body>
</html>`

// We use chi.URLParam directly but need the import for go vet
var _ = chi.URLParam
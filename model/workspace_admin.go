package model

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
)

// AdminWorkspace exposes the settings needed for site administration without
// returning member details, invitations, keys or payment records.
type AdminWorkspace struct {
	Workspace
	OwnerName    string             `json:"owner_name"`
	MemberCount  int64              `json:"member_count"`
	Plan         string             `json:"plan"`
	Seats        int                `json:"seats"`
	BillingGroup string             `json:"billing_group"`
	IsClosed     bool               `json:"closed"`
	Ratios       map[string]float64 `json:"group_ratios"`
	CanEdit      bool               `json:"can_edit"`
	Revision     string             `json:"revision"`
}

// Balance changes and renewals do not conflict with editing the name or prices.
func (w Workspace) adminRevision() string {
	return workspaceDigest(w.Name + "\x00" + w.GroupRatios)
}

func (w Workspace) canEditSettings(role int, owner *User) bool {
	return !w.Closed && (role == common.RoleRootUser ||
		(role >= common.RoleAdminUser && owner != nil && owner.Id > 0 && owner.Id == w.OwnerId && role > owner.Role))
}

func ListAdminWorkspaces(role int, keyword, status string, page *common.PageInfo) error {
	query := DB.Model(&Workspace{})
	switch status {
	case "active", "closed":
		query = query.Where("closed = ?", status == "closed")
	case "":
	default:
		return common.NewMessage("Invalid parameters")
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(keyword)) + "%"
		owners := DB.Model(&User{}).Select("id").Where("LOWER(username) LIKE ? ESCAPE '!'", pattern)
		filter := DB.Where("LOWER(name) LIKE ? ESCAPE '!' OR owner_id IN (?)", pattern, owners)
		if id, err := strconv.Atoi(keyword); err == nil && id > 0 {
			filter = filter.Or("id = ? OR owner_id = ?", id, id)
		}
		query = query.Where(filter)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	page.SetTotal(int(total))
	var spaces []Workspace
	if err := query.Order("id DESC").Offset(page.GetStartIdx()).Limit(page.PageSize).Find(&spaces).Error; err != nil {
		return err
	}
	rows := make([]AdminWorkspace, len(spaces))
	if len(rows) == 0 {
		page.SetItems(rows)
		return nil
	}
	ids := make([]int, len(spaces))
	ownerIDs := make([]int, len(spaces))
	byID := make(map[int]*AdminWorkspace, len(spaces))
	for i, w := range spaces {
		ids[i], ownerIDs[i] = w.Id, w.OwnerId
		ratios, err := ratio_setting.ParseUserGroupRatios(w.GroupRatios)
		if err != nil {
			return err
		}
		rows[i] = AdminWorkspace{
			Workspace: w, IsClosed: w.Closed, Ratios: ratios,
			Revision: w.adminRevision(), BillingGroup: "default",
		}
		byID[w.Id] = &rows[i]
	}
	var owners []*User
	if err := DB.Select("id", "username", "role").Where("id IN ?", ownerIDs).Find(&owners).Error; err != nil {
		return err
	}
	byOwner := make(map[int]*User, len(owners))
	for _, owner := range owners {
		byOwner[owner.Id] = owner
	}
	for i := range rows {
		owner := byOwner[rows[i].OwnerId]
		if owner != nil {
			rows[i].OwnerName = owner.Username
		}
		rows[i].CanEdit = rows[i].canEditSettings(role, owner)
	}
	var counts []struct {
		WorkspaceId int
		Members     int64
	}
	if err := DB.Model(&WorkspaceMember{}).Select("workspace_id, COUNT(*) AS members").Where("workspace_id IN ?", ids).Group("workspace_id").Scan(&counts).Error; err != nil {
		return err
	}
	for _, count := range counts {
		byID[count.WorkspaceId].MemberCount = count.Members
	}
	now := common.GetTimestamp()
	var plans []WorkspaceSubscription
	if err := DB.Where("workspace_id IN ? AND start_time <= ? AND end_time > ?", ids, now, now).Find(&plans).Error; err != nil {
		return err
	}
	for _, plan := range plans {
		row := byID[plan.WorkspaceId]
		row.Plan, row.Seats = plan.Title, plan.Seats
		if plan.withinWindow(now) {
			row.BillingGroup = plan.UserGroup
		}
	}
	page.SetItems(rows)
	return nil
}

func UpdateWorkspaceSettings(role int, op WorkspaceMutation) error {
	name := strings.TrimSpace(op.Name)
	if !validWorkspaceName(name) || op.GroupRatios == nil {
		return common.NewMessage("Invalid parameters")
	}
	raw := strings.TrimSpace(*op.GroupRatios)
	ratios, err := ratio_setting.ParseUserGroupRatios(raw)
	if err != nil || raw == "null" {
		return common.NewMessage("Each group ratio must be a number between 0 and 100")
	}
	normalized := ""
	if len(ratios) > 0 {
		for group := range ratios {
			if group == "auto" || !ratio_setting.ContainsGroupRatio(group) {
				return common.NewMessage("Select an existing token group")
			}
		}
		data, err := common.Marshal(ratios)
		if err != nil {
			return err
		}
		normalized = string(data)
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		w, err := lockWorkspace(tx, op.WorkspaceId)
		if err != nil {
			return err
		}
		var owner User
		if err := tx.Select("id", "role").Where("id = ?", w.OwnerId).Limit(1).Find(&owner).Error; err != nil {
			return err
		}
		if !w.canEditSettings(role, &owner) {
			return ErrWorkspaceAccess
		}
		if w.adminRevision() != op.Revision {
			return common.NewMessage("Workspace settings changed. Refresh the list and try again.")
		}
		return tx.Model(w).Updates(map[string]any{"name": name, "group_ratios": normalized}).Error
	})
}

package projectgroups

import (
	"time"

	module "busypeople.tech/server/internal/pkg/projects"
	projectsResource "busypeople.tech/server/internal/pkg/rest/resources/projects"
	workspacesResource "busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

// ProjectGroupOutput is a project group as the caller sees it.
type ProjectGroupOutput struct {
	ID               types.IDV7 `json:"id"`
	Workspace        types.IDV7 `json:"workspace"`
	Name             string     `json:"name"`
	Slug             string     `json:"slug"               description:"URL-friendly identifier, unique among the workspace's groups"`
	Description      string     `json:"description"`
	LucideIcon       string     `json:"lucide_icon"`
	Private          bool       `json:"private"            description:"Seen only by its members and the workspace admins"`
	MembersCount     uint64     `json:"members_count"      description:"Number of members, admins included"`
	AdminsCount      uint64     `json:"admins_count"       description:"Number of admins"`
	ProjectsCount    uint64     `json:"projects_count"     description:"Number of projects of the group the caller sees"`
	MyRole           string     `json:"my_role"            description:"The caller's role in the group: admin, member or none"                                                                                                 validate:"oneof=admin member none"`
	CanManage        bool       `json:"can_manage"         description:"The caller may change the group and its members: group admin or workspace admin"`
	CanCreateProject bool       `json:"can_create_project" description:"The caller may create a project in the group (POST /projects with group): group admin or workspace admin; the workspace's project quota still applies"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// GroupsOutput is a paginated list of project groups.
type GroupsOutput struct {
	List []ProjectGroupOutput `json:"list" description:"List of project groups" validate:"required"`
}

// ProjectGroupWithProjectsOutput is a project group with the projects of it
// the caller sees.
type ProjectGroupWithProjectsOutput struct {
	ProjectGroupOutput

	Projects []projectsResource.ProjectOutput `json:"projects" description:"The projects of the group the caller sees, by name" validate:"required"`
}

// GroupMemberOutput is a member of a project group, in the shape of a
// project member without where the rights come from. `is_admin` is the
// group admin flag.
type GroupMemberOutput struct {
	UserID    types.IDV7                              `json:"user_id"`
	Email     string                                  `json:"email"`
	IsAdmin   bool                                    `json:"is_admin"             description:"User is an admin of the group"`
	Since     time.Time                               `json:"since"                description:"Date the user joined the group"`
	Title     string                                  `json:"title,omitempty"`
	FirstName string                                  `json:"first_name,omitempty"`
	LastName  string                                  `json:"last_name,omitempty"`
	Nickname  string                                  `json:"nickname,omitempty"`
	Position  *string                                 `json:"position"             description:"The member's position in the workspace, null without one"`
	Picture   *workspacesResource.MemberPictureOutput `json:"picture"              description:"The member's profile picture in the workspace, null without one or when the workspace does not use them"`
}

// GroupMembersOutput is a paginated list of project group members.
type GroupMembersOutput struct {
	List []GroupMemberOutput `json:"list" description:"List of project group members" validate:"required"`
}

// NewProjectGroupOutput returns the REST output of a project group.
func NewProjectGroupOutput(g module.ProjectGroup) ProjectGroupOutput {
	return ProjectGroupOutput{
		ID:               g.ID,
		Workspace:        g.Workspace,
		Name:             g.Name,
		Slug:             g.Slug,
		Description:      g.Description,
		LucideIcon:       g.LucideIcon,
		Private:          g.Private,
		MembersCount:     numbers.Unsigned[uint64](g.MembersCount),
		AdminsCount:      numbers.Unsigned[uint64](g.AdminsCount),
		ProjectsCount:    numbers.Unsigned[uint64](g.ProjectsCount),
		MyRole:           string(g.MyRole),
		CanManage:        g.CanManage,
		CanCreateProject: g.CanManage,
		CreatedAt:        g.CreatedAt,
		UpdatedAt:        g.UpdatedAt,
	}
}

// NewGroupMemberOutput returns the REST output of a project group member.
func NewGroupMemberOutput(m module.ProjectMember) GroupMemberOutput {
	return GroupMemberOutput{
		UserID:    m.UserID,
		Email:     m.Email,
		IsAdmin:   m.IsAdmin,
		Since:     m.Since,
		Title:     m.Title,
		FirstName: m.FirstName,
		LastName:  m.LastName,
		Nickname:  m.Nickname,
		Position:  m.Position,
		Picture:   workspacesResource.NewMemberPictureOutput(m.Picture),
	}
}

package documents

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Plan features of the documents base, each gating a workspace setting
// (on by default): a plan leaving one out turns it off.
const (
	FeatureCoediting plans.Feature = "documents_coediting"
	FeatureComments  plans.Feature = "documents_comments"
	FeatureApprovals plans.Feature = "documents_approvals"
	FeatureTemplates plans.Feature = "documents_templates"
	FeatureImports   plans.Feature = "documents_imports"
	FeatureExports   plans.Feature = "documents_exports"

	WorkspaceCoediting workspacesettings.Key = "documents.coediting"
	WorkspaceComments  workspacesettings.Key = "documents.comments"
	WorkspaceApprovals workspacesettings.Key = "documents.approvals"
	WorkspaceTemplates workspacesettings.Key = "documents.templates"
	WorkspaceImports   workspacesettings.Key = "documents.imports"
	WorkspaceExports   workspacesettings.Key = "documents.exports"
)

// Plan limits of the documents base, capping workspace settings.
const (
	// PlanLimitVersions caps the versions a page keeps.
	PlanLimitVersions plans.LimitKey = "documents_versions"
	// PlanLimitExportSize caps the size of an export, in MiB.
	PlanLimitExportSize plans.LimitKey = "documents_export_mb"

	// WorkspaceVersionsKept is how many versions a page keeps; older ones
	// are deleted.
	WorkspaceVersionsKept workspacesettings.Key = "documents.versions_kept"
	// WorkspaceExportMaxMB is the largest export, in MiB.
	WorkspaceExportMaxMB workspacesettings.Key = "documents.export_max_mb"

	// SettingsVersionsKeptCap and SettingsExportMaxMBCap cap them on the
	// instance.
	SettingsVersionsKeptCap settings.Key = "versions_kept_cap"
	SettingsExportMaxMBCap  settings.Key = "export_max_mb_cap"

	// MinVersionsKept is the fewest versions a page keeps.
	MinVersionsKept = 10
)

// ErrNotAllowed is returned when the workspace turned a documents feature
// off, or its plan leaves it out.
var ErrNotAllowed = errors.New("the workspace does not allow this")

// Allowed checks a documents feature's workspace setting is on, returning
// [ErrNotAllowed] otherwise.
func (i *Instance) Allowed(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) error {
	on, err := i.workspaceSettings.Bool(ctx, workspace, key)
	if err != nil {
		return fmt.Errorf("failed to read a documents setting: %w", err)
	}
	if !on {
		return ErrNotAllowed
	}
	return nil
}

// Limit reads a documents limit of a workspace (its setting, capped by
// its plan).
func (i *Instance) Limit(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error) {
	v, err := i.workspaceSettings.Int(ctx, workspace, key)
	if err != nil {
		return 0, fmt.Errorf("failed to read a documents limit: %w", err)
	}
	return v, nil
}

// positiveCap checks an instance cap is at least 1.
func positiveCap(_ context.Context, _ *settings.Instance, value any) error {
	if v, _ := value.(int64); v < 1 {
		return errors.New("value must be at least 1")
	}
	return nil
}

//nolint:funlen // One registration per feature, literal titles for xgettext.
func init() {
	if err := plans.RegisterFeature(
		plans.FeatureInfo{
			Key:   FeatureCoediting,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Co-editing"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Several members editing a page at once",
			),
		},
		plans.FeatureInfo{
			Key:         FeatureComments,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page comments"),
			Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "Comment threads on pages"),
		},
		plans.FeatureInfo{
			Key:   FeatureApprovals,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page approvals"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Approving page versions, or asking for changes",
			),
		},
		plans.FeatureInfo{
			Key:   FeatureTemplates,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page templates"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Pages used as templates for new pages",
			),
		},
		plans.FeatureInfo{
			Key:   FeatureImports,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page imports"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Importing pages from Markdown or HTML",
			),
		},
		plans.FeatureInfo{
			Key:   FeatureExports,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Document exports"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Exporting documents as Markdown, HTML, DOCX or PDF",
			),
		},
	); err != nil {
		panic(err)
	}
	if err := plans.RegisterLimit(
		plans.LimitInfo{
			Key:         PlanLimitVersions,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Versions kept"),
			Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "Most versions a page keeps"),
		},
		plans.LimitInfo{
			Key:   PlanLimitExportSize,
			Title: i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Export size"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Largest document export, in MiB",
			),
		},
	); err != nil {
		panic(err)
	}
	if err := settings.Register(
		settings.RegisterParams{
			Key:       SettingsVersionsKeptCap,
			Category:  SettingsCategory,
			Default:   int64(10000),
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Most versions kept"),
			Validator: positiveCap,
			Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT,
				"Most versions a workspace can let a page keep"),
		},
		settings.RegisterParams{
			Key:       SettingsExportMaxMBCap,
			Category:  SettingsCategory,
			Default:   int64(100),
			Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Largest export"),
			Validator: positiveCap,
			Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT,
				"Largest document export a workspace can allow, in MiB"),
		},
	); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key:     WorkspaceCoediting,
			Default: true,
			Feature: FeatureCoediting,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Co-editing"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Lets several members edit a page at once",
			),
		},
		workspacesettings.RegisterParams{
			Key: WorkspaceComments, Default: true, Feature: FeatureComments,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page comments"),
			Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "Lets members comment on pages"),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceApprovals,
			Default: true,
			Feature: FeatureApprovals,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page approvals"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Lets members approve page versions, or ask for changes",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceTemplates,
			Default: true,
			Feature: FeatureTemplates,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page templates"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Lets members use pages as templates for new pages",
			),
		},
		workspacesettings.RegisterParams{
			Key:     WorkspaceImports,
			Default: true,
			Feature: FeatureImports,
			Title:   i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Page imports"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Lets members import pages from Markdown or HTML",
			),
		},
		workspacesettings.RegisterParams{
			Key: WorkspaceExports, Default: true, Feature: FeatureExports,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Document exports"),
			Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "Lets members export documents"),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceVersionsKept,
			Default:     int64(1000),
			Min:         MinVersionsKept,
			CapCategory: SettingsCategory,
			CapKey:      SettingsVersionsKeptCap,
			PlanLimit:   PlanLimitVersions,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Versions kept"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Versions a page keeps; older ones are deleted",
			),
		},
		workspacesettings.RegisterParams{
			Key:         WorkspaceExportMaxMB,
			Default:     int64(50),
			Min:         1,
			CapCategory: SettingsCategory,
			CapKey:      SettingsExportMaxMBCap,
			PlanLimit:   PlanLimitExportSize,
			Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Export size"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Largest document export, in MiB",
			),
		},
	); err != nil {
		panic(err)
	}
}

//go:generate bptool go-enum --output-suffix=.enum --marshal --names
package messages

// Type contains the message types.
/*
ENUM(
	ProjectAddedMember,					// A user has been added as member of a project
	ProjectCreated,						// A project has been created
	ProjectDeleted,						// A project has been deleted
	ProjectGrantAdmin,					// A user has been granted admin on a project
	ProjectRemovedMember,				// A user has been removed as member of a project
	ProjectRevokeAdmin,					// An admin has been revoked on a project
	ProjectUpdated,						// A project has been updated
	ProjectGroupAddedMember,			// A user has been added as member of a project group
	ProjectGroupCreated,				// A project group has been created
	ProjectGroupDeleted,				// A project group has been deleted
	ProjectGroupGrantAdmin,				// A user has been granted admin on a project group
	ProjectGroupRemovedMember,			// A user has been removed as member of a project group
	ProjectGroupRevokeAdmin,			// An admin has been revoked on a project group
	ProjectGroupUpdated,				// A project group has been updated
	ProjectsAccessChanged,				// A user gained or lost projects through a project group (routed by workspace)
	ProjectsFavoritesChanged,			// A user added or removed a favorite project (routed by workspace)

	TaskArchived,						// A task has been archived (or unarchived)
	TaskCompleted,						// A task has been marked complete (or reopened)
	TaskCreated,						// A task has been created
	TaskDeleted,						// A task has been deleted
	TaskUpdated,						// A task has been updated

	DocumentArchived,					// A document has been archived (or unarchived)
	DocumentCreated,					// A document has been created
	DocumentDeleted,					// A document has been deleted
	DocumentUpdated,					// A document has been updated
	DocumentVersionCreated,				// A new document version has been created

	CallAudioRefused,					// A person refused a bot their audio with a call's media server (the SFU)
	CallBotChanged,						// A bot left a call, or people answered it: the SFU applies it (routed by workspace)
	CallBotState,						// A bot reached a call's media server, or lost it (the SFU)
	CallDeviceLeft,						// A device left a call's media server for good (the SFU)
	CallEnded,							// The call of a calendar event ended: the SFU closes its room (routed by workspace)
	CallGuestRemoved,					// A guest lost access to a call: the SFU closes their sessions (routed by workspace)
	CallQuotaReached,					// A call's room ended as the workspace ran out of call hours (the SFU)
	CallNodeLost,						// The media server of a call is gone: the chats end the call
	CallNodesChanged,					// The call nodes or the keys of the calls changed (settings channel)
	ChatEvent,							// A chat changed (routed by workspace)
	CalendarEvent,						// A calendar or its events changed (routed by workspace)
	DocumentEvent,						// The documents tree, an access or a version changed (routed by workspace)
	NotificationCreated,				// Members were notified (routed by workspace)
	NotificationsRead,					// A member marked notifications read (routed by workspace)
	ProjectEvent,						// A project, its board or a task changed (routed by workspace)
	ProjectGroupEvent,					// A project group, its members or its labels changed (routed by workspace)
	E2EEIdentityUpdated,				// A user's encryption identity or devices changed
	GeoIPUpdated,						// A new GeoIP database was stored: every instance reloads it (settings channel)
	IntegrationChanged,					// An integration of a workspace was added, changed or removed (routed by workspace)
	IntegrationEventStored,				// An event was stored for an integration, for its realtime sockets (routed by workspace)
	IntegrationSource,					// A change of a workspace integrations may hear about (normal channel, see integrationevents)
	PresenceChanged,					// A user's presence changed (routed by workspace)
	RealtimeDisconnect,					// A user's realtime sockets must close (routed by workspace)
	SessionRenamed,						// A user named one of their sessions
	SessionStarted,						// A user signed in: a session was opened
	SessionsEnded,						// Sessions of a user ended (signed out, ended from another session, password changed)

	PlanUpdated,						// A plan's features or limits changed
	SettingUpdated, 					// A setting was updated

	StorageObjectCreated, 				// An object was created in the storage

	UserCreated, 						// A user has been created
	UserLogin, 							// A user logged in
	UserLogout, 						// A user logged out
	UserUpdated, 						// A user has been updated

	WorkspaceAddedBot,					// The bot of an integration has been added to a workspace, or brought back
	WorkspaceAddedMember,				// A user has been added as member of a workspace
	WorkspaceCreated, 					// A workspace has been created
	WorkspaceDeleted,					// A workspace has been deleted (its purge comes later)
	WorkspaceEmojiChanged,				// A custom emoji was added to a workspace or deleted (routed by workspace)
	WorkspaceGrantAdmin, 				// A user has been granted admin on a workspace
	WorkspaceMemberUpdated,				// A member's workspace names or position changed (routed by workspace)
	WorkspaceRemovedMember,				// A user has been removed as member of a workspace
	WorkspaceRevokeAdmin, 				// An admin has been revoked on a workspace
	WorkspacePlanChanged,				// Another plan, or none, was assigned to a workspace
	WorkspaceSettingsCut,				// A plan change turned off or lowered settings of a workspace
	WorkspaceStateChanged,				// A workspace's state was set: active, read_only or locked (routed by workspace)
	WorkspaceMemberErased,				// A former member's data was erased from a workspace (routed by workspace)
	WorkspaceUpdated, 					// A workspace has been updated
).
*/
type Type string

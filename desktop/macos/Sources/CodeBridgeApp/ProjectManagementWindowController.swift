import AppKit
import CodeBridgeIPC

final class ProjectManagementWindowController: NSWindowController, NSTableViewDataSource, NSTableViewDelegate {
    typealias FetchProjects = () throws -> [ProjectRecord]
    typealias AddProject = (_ path: String, _ name: String) throws -> ProjectRecord
    typealias RenameProject = (_ id: String, _ name: String) throws -> ProjectRecord
    typealias ArchiveProject = (_ id: String) throws -> ProjectRecord
    typealias FetchSessions = (_ projectID: String) throws -> [ProjectSessionRecord]
    typealias OpenSession = (_ projectID: String, _ title: String) throws -> ProjectSessionRecord
    typealias ArchiveSession = (_ id: String) throws -> ProjectSessionRecord

    private let fetchProjects: FetchProjects
    private let addProject: AddProject
    private let renameProject: RenameProject
    private let archiveProject: ArchiveProject
    private let fetchSessions: FetchSessions
    private let openSession: OpenSession
    private let archiveSession: ArchiveSession
    private let worker = DispatchQueue(label: "com.codebridge.app.projects", qos: .userInitiated)

    private(set) var projects: [ProjectRecord] = []
    private(set) var sessions: [ProjectSessionRecord] = []
    private(set) var loading = false
    private(set) var lastError: String?
    let projectTable = NSTableView()
    let sessionTable = NSTableView()
    let statusLabel = NSTextField(wrappingLabelWithString: "")
    let spinner = NSProgressIndicator()
    let addButton = NSButton(title: "", target: nil, action: nil)
    let renameButton = NSButton(title: "", target: nil, action: nil)
    let archiveProjectButton = NSButton(title: "", target: nil, action: nil)
    let newSessionButton = NSButton(title: "", target: nil, action: nil)
    let archiveSessionButton = NSButton(title: "", target: nil, action: nil)
    var folderPicker: (() -> URL?)?
    var textPrompt: ((_ title: String, _ value: String) -> String?)?
    var confirmArchive: ((_ title: String, _ detail: String) -> Bool)?

    init(fetchProjects: @escaping FetchProjects = { try ProjectManagementClient().projects() },
         addProject: @escaping AddProject = { try ProjectManagementClient().add(root: $0, name: $1) },
         renameProject: @escaping RenameProject = { try ProjectManagementClient().rename(id: $0, name: $1) },
         archiveProject: @escaping ArchiveProject = { try ProjectManagementClient().archiveProject(id: $0) },
         fetchSessions: @escaping FetchSessions = { try ProjectManagementClient().sessions(projectID: $0) },
         openSession: @escaping OpenSession = { try ProjectManagementClient().openSession(projectID: $0, title: $1) },
         archiveSession: @escaping ArchiveSession = { try ProjectManagementClient().archiveSession(id: $0) }) {
        self.fetchProjects = fetchProjects
        self.addProject = addProject
        self.renameProject = renameProject
        self.archiveProject = archiveProject
        self.fetchSessions = fetchSessions
        self.openSession = openSession
        self.archiveSession = archiveSession
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 880, height: 600),
                              styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
        window.title = L10n.text("projects.window.title", fallback: "My Projects")
        window.isReleasedWhenClosed = false
        super.init(window: window)
        build()
    }

    required init?(coder: NSCoder) { nil }

    func present() {
        showWindow(nil)
        window?.center()
        window?.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        reloadProjects()
    }

    private func build() {
        guard let window else { return }
        let root = NSStackView(); root.orientation = .vertical; root.spacing = 12; root.translatesAutoresizingMaskIntoConstraints = false
        let title = NSTextField(labelWithString: L10n.text("projects.subtitle", fallback: "Choose project context for ChatGPT and Agent work"))
        title.font = .systemFont(ofSize: 20, weight: .semibold)
        root.addArrangedSubview(title)
        statusLabel.textColor = .secondaryLabelColor; root.addArrangedSubview(statusLabel)

        configureTable(projectTable, columns: [
            ("name", L10n.text("projects.column.name", fallback: "Project"), 180),
            ("path", L10n.text("projects.column.path", fallback: "Folder"), 360),
            ("status", L10n.text("projects.column.status", fallback: "Status"), 100),
        ])
        configureTable(sessionTable, columns: [
            ("title", L10n.text("sessions.column.title", fallback: "Session"), 260),
            ("owner", L10n.text("sessions.column.owner", fallback: "Used by"), 160),
            ("status", L10n.text("sessions.column.status", fallback: "Status"), 100),
        ])
        let projectScroll = scroll(projectTable); let sessionScroll = scroll(sessionTable)
        projectScroll.heightAnchor.constraint(greaterThanOrEqualToConstant: 190).isActive = true
        sessionScroll.heightAnchor.constraint(greaterThanOrEqualToConstant: 150).isActive = true
        root.addArrangedSubview(projectScroll)

        addButton.title = L10n.text("projects.add", fallback: "Add Project…")
        renameButton.title = L10n.text("projects.rename", fallback: "Rename…")
        archiveProjectButton.title = L10n.text("projects.archive", fallback: "Remove Registration…")
        let projectActions = NSStackView(views: [addButton, renameButton, archiveProjectButton]); projectActions.orientation = .horizontal; projectActions.spacing = 8
        root.addArrangedSubview(projectActions)
        let sessionsHeading = NSTextField(labelWithString: L10n.text("sessions.heading", fallback: "Sessions")); sessionsHeading.font = .systemFont(ofSize: 15, weight: .semibold)
        root.addArrangedSubview(sessionsHeading); root.addArrangedSubview(sessionScroll)
        newSessionButton.title = L10n.text("sessions.new", fallback: "New Session…")
        archiveSessionButton.title = L10n.text("sessions.archive", fallback: "Archive Session…")
        spinner.style = .spinning; spinner.controlSize = .small; spinner.isDisplayedWhenStopped = false
        let sessionActions = NSStackView(views: [newSessionButton, archiveSessionButton, spinner]); sessionActions.orientation = .horizontal; sessionActions.spacing = 8
        root.addArrangedSubview(sessionActions)

        addButton.target = self; addButton.action = #selector(addProjectAction)
        renameButton.target = self; renameButton.action = #selector(renameProjectAction)
        archiveProjectButton.target = self; archiveProjectButton.action = #selector(archiveProjectAction)
        newSessionButton.target = self; newSessionButton.action = #selector(newSessionAction)
        archiveSessionButton.target = self; archiveSessionButton.action = #selector(archiveSessionAction)
        for (button, id) in [(addButton, "projects.add"), (renameButton, "projects.rename"), (archiveProjectButton, "projects.archive"), (newSessionButton, "sessions.new"), (archiveSessionButton, "sessions.archive")] {
            button.setAccessibilityIdentifier(id)
        }

        window.contentView = NSView(); window.contentView?.addSubview(root)
        NSLayoutConstraint.activate([
            root.leadingAnchor.constraint(equalTo: window.contentView!.leadingAnchor, constant: 24),
            root.trailingAnchor.constraint(equalTo: window.contentView!.trailingAnchor, constant: -24),
            root.topAnchor.constraint(equalTo: window.contentView!.topAnchor, constant: 22),
            root.bottomAnchor.constraint(lessThanOrEqualTo: window.contentView!.bottomAnchor, constant: -22),
        ])
        updateControls()
    }

    private func configureTable(_ table: NSTableView, columns: [(String, String, CGFloat)]) {
        for (id, title, width) in columns {
            let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier(id)); column.title = title; column.width = width
            table.addTableColumn(column)
        }
        table.headerView = NSTableHeaderView(); table.usesAlternatingRowBackgroundColors = true
        table.delegate = self; table.dataSource = self; table.allowsEmptySelection = true
        table.target = self; table.action = #selector(selectionChanged)
    }

    private func scroll(_ table: NSTableView) -> NSScrollView {
        let view = NSScrollView(); view.hasVerticalScroller = true; view.borderType = .bezelBorder; view.documentView = table
        return view
    }

    func numberOfRows(in tableView: NSTableView) -> Int { tableView == projectTable ? projects.count : sessions.count }

    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
        guard let column = tableColumn else { return nil }
        let text = NSTextField(labelWithString: ""); text.lineBreakMode = .byTruncatingMiddle
        if tableView == projectTable {
            let project = projects[row]
            switch column.identifier.rawValue {
            case "name": text.stringValue = project.name
            case "path": text.stringValue = project.roots.first?.path ?? L10n.text("common.unavailable", fallback: "Unavailable")
            default: text.stringValue = projectStatus(project)
            }
        } else {
            let session = sessions[row]
            switch column.identifier.rawValue {
            case "title": text.stringValue = session.title.isEmpty ? L10n.text("sessions.untitled", fallback: "Untitled Session") : session.title
            case "owner": text.stringValue = session.caller_class == "remote_ai" ? "ChatGPT" : L10n.text("sessions.owner.local", fallback: "This Mac")
            default: text.stringValue = session.status == "open" ? L10n.text("common.active", fallback: "Active") : L10n.text("common.archived", fallback: "Archived")
            }
        }
        return text
    }

    func tableViewSelectionDidChange(_ notification: Notification) {
        if notification.object as? NSTableView === projectTable { reloadSessions() }
        updateControls()
    }

    @objc private func selectionChanged() { updateControls() }

    private var selectedProject: ProjectRecord? {
        guard projects.indices.contains(projectTable.selectedRow) else { return nil }
        return projects[projectTable.selectedRow]
    }
    private var selectedSession: ProjectSessionRecord? {
        guard sessions.indices.contains(sessionTable.selectedRow) else { return nil }
        return sessions[sessionTable.selectedRow]
    }

    private func projectStatus(_ project: ProjectRecord) -> String {
        if project.status == "archived" { return L10n.text("common.archived", fallback: "Archived") }
        if project.roots.allSatisfy(\.available) { return L10n.text("projects.available", fallback: "Available") }
        return L10n.text("projects.missing", fallback: "Folder unavailable")
    }

    private func updateControls() {
        let active = selectedProject?.status == "active"
        renameButton.isEnabled = active && !loading
        archiveProjectButton.isEnabled = active && !loading
        newSessionButton.isEnabled = active && !loading
        archiveSessionButton.isEnabled = selectedSession?.status == "open" && !loading
        addButton.isEnabled = !loading
    }

    private func busy(_ active: Bool) {
        loading = active; active ? spinner.startAnimation(nil) : spinner.stopAnimation(nil); updateControls()
    }

    private func reloadProjects(select id: String? = nil) {
        busy(true); statusLabel.stringValue = L10n.text("projects.loading", fallback: "Loading projects…")
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.fetchProjects() }
            DispatchQueue.main.async {
                self.busy(false)
                switch result {
                case .success(let projects):
                    self.projects = projects; self.lastError = nil; self.projectTable.reloadData()
                    let target = id.flatMap { value in projects.firstIndex(where: { $0.project_id == value }) } ?? (projects.isEmpty ? nil : 0)
                    if let target { self.projectTable.selectRowIndexes(IndexSet(integer: target), byExtendingSelection: false) }
                    self.statusLabel.stringValue = projects.isEmpty ? L10n.text("projects.empty", fallback: "No projects registered. Add a folder to begin.") : L10n.format("projects.count", fallback: "%d projects", projects.count)
                    self.reloadSessions()
                case .failure(let error): self.show(error)
                }
            }
        }
    }

    private func reloadSessions(select id: String? = nil) {
        guard let project = selectedProject else { sessions = []; sessionTable.reloadData(); updateControls(); return }
        busy(true)
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try self.fetchSessions(project.project_id) }
            DispatchQueue.main.async {
                self.busy(false)
                switch result {
                case .success(let sessions):
                    self.sessions = sessions; self.sessionTable.reloadData()
                    if let id, let index = sessions.firstIndex(where: { $0.session_id == id }) { self.sessionTable.selectRowIndexes(IndexSet(integer: index), byExtendingSelection: false) }
                case .failure(let error): self.show(error)
                }
            }
        }
    }

    private func show(_ error: Error) {
        lastError = String(describing: error); statusLabel.stringValue = L10n.text("projects.error", fallback: "Project information is unavailable. Refresh or check Connection Details.")
    }

    private func pickFolder() -> URL? {
        if let folderPicker { return folderPicker() }
        let panel = NSOpenPanel(); panel.canChooseDirectories = true; panel.canChooseFiles = false; panel.allowsMultipleSelection = false; panel.canCreateDirectories = false
        panel.prompt = L10n.text("projects.choose", fallback: "Choose")
        return panel.runModal() == .OK ? panel.url : nil
    }

    private func prompt(title: String, value: String) -> String? {
        if let textPrompt { return textPrompt(title, value) }
        let alert = NSAlert(); alert.messageText = title; let field = NSTextField(string: value); field.frame.size.width = 360; alert.accessoryView = field
        alert.addButton(withTitle: L10n.text("common.save", fallback: "Save")); alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel"))
        return alert.runModal() == .alertFirstButtonReturn ? field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines) : nil
    }

    private func confirms(title: String, detail: String) -> Bool {
        if let confirmArchive { return confirmArchive(title, detail) }
        let alert = NSAlert(); alert.alertStyle = .warning; alert.messageText = title; alert.informativeText = detail
        alert.addButton(withTitle: L10n.text("common.cancel", fallback: "Cancel")); alert.addButton(withTitle: L10n.text("common.remove", fallback: "Remove"))
        return alert.runModal() == .alertSecondButtonReturn
    }

    @objc private func addProjectAction() {
        guard let url = pickFolder(), let name = prompt(title: L10n.text("projects.name.prompt", fallback: "Project name"), value: url.lastPathComponent), !name.isEmpty else { return }
        mutate { try self.addProject(url.path, name) } complete: { self.reloadProjects(select: $0.project_id) }
    }

    @objc private func renameProjectAction() {
        guard let project = selectedProject, let name = prompt(title: L10n.text("projects.rename.prompt", fallback: "Rename project"), value: project.name), !name.isEmpty else { return }
        mutate { try self.renameProject(project.project_id, name) } complete: { self.reloadProjects(select: $0.project_id) }
    }

    @objc private func archiveProjectAction() {
        guard let project = selectedProject, confirms(title: L10n.text("projects.archive.confirm", fallback: "Remove this project registration?"), detail: L10n.text("projects.archive.detail", fallback: "Files on disk are not deleted. Open Sessions are archived; active work must be stopped first.")) else { return }
        mutate { try self.archiveProject(project.project_id) } complete: { _ in self.reloadProjects() }
    }

    @objc private func newSessionAction() {
        guard let project = selectedProject, let title = prompt(title: L10n.text("sessions.title.prompt", fallback: "Session title"), value: "" ) else { return }
        mutate { try self.openSession(project.project_id, title) } complete: { self.reloadSessions(select: $0.session_id) }
    }

    @objc private func archiveSessionAction() {
        guard let session = selectedSession, confirms(title: L10n.text("sessions.archive.confirm", fallback: "Archive this Session?"), detail: L10n.text("sessions.archive.detail", fallback: "History is kept. Active work must be stopped first.")) else { return }
        mutate { try self.archiveSession(session.session_id) } complete: { _ in self.reloadSessions() }
    }

    private func mutate<T>(_ operation: @escaping () throws -> T, complete: @escaping (T) -> Void) {
        busy(true)
        worker.async { [weak self] in
            guard let self else { return }
            let result = Result { try operation() }
            DispatchQueue.main.async {
                self.busy(false)
                switch result { case .success(let value): complete(value); case .failure(let error): self.show(error) }
            }
        }
    }
}

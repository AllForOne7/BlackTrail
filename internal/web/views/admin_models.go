package views

import "strconv"

// AdminTask is a line of a list of tasks.
type AdminTask struct {
	ID                 int64
	Title, Topic       string
	Track, Status      string
	Difficulty, Points int
	Author, Updated    string
	Solvers            int
	Fallback           bool // the title is in the other language
}

// AdminNote is a remark on the first page.
type AdminNote struct {
	Text string
	N    int
}

// AdminOverview is the first page of the admin.
type AdminOverview struct {
	TopicsDraft, TopicsPublished           int
	TasksDraft, TasksPublished, TasksFiled int
	ArticlesDraft, ArticlesPublished       int
	Recent                                 []AdminTask
	Notes                                  []AdminNote
	Admin                                  bool
}

// AdminTopic is a line of the list of topics.
type AdminTopic struct {
	ID                    int64
	Title, Slug           string
	Status, Author        string
	Tasks, Articles       int
	First, Last           bool
	Fallback              bool
	Position              int
	TrackName, TrackClass string
}

// AdminTopics is the list of topics by track.
type AdminTopics struct {
	Tracks []AdminTrack
	Admin  bool
	Flash  string // key of a short text, after a change
}

// AdminTrack is the topics of one track.
type AdminTrack struct {
	Track  string
	Topics []AdminTopic
}

// TopicForm is the form of a topic.
type TopicForm struct {
	ID                       int64 // 0 for a new topic
	Version                  string
	Track, Slug, Status      string
	TitleUK, TitleEN         string
	DescriptionUK, DescrEN   string
	Locked                   bool // published: the address and the track are fixed
	Errors                   map[string]string
	Banner, Kind             string
	Flash                    string
	Tasks, Articles          int
	TitleForHeading, Updated string
}

// AdminTasks is the list of tasks with its filter and page.
type AdminTasks struct {
	Rows                       []AdminTask
	Total, Page, Pages         int
	Query, Status, Track, Diff string
	Author                     string
	Admin                      bool
	PrevURL, NextURL, ResetURL string
	Filtered                   bool
	Flash                      string
}

// TopicChoice is a topic offered in the task form.
type TopicChoice struct {
	ID    int64
	Title string
	Track string
}

// QuestionRow is one question in the task form.
type QuestionRow struct {
	N                  int
	ID                 int64
	PromptUK, PromptEN string
	Points, Format     string
	HasAnswer          bool
	Answer             string // readable for administrators only
	Solves             int
	Remove             bool
}

// HintRow is one hint in the task form.
type HintRow struct {
	N              int
	ID             int64
	TextUK, TextEN string
	Remove         bool
}

// CheckLine is a line of the list of what a task needs before publishing.
type CheckLine struct {
	Text     string
	OK, Warn bool
}

// TaskForm is the form of a task.
type TaskForm struct {
	// Who has answered in the task; for administrators only.
	ShowSolves bool
	Solves     []SolveRow

	// TopicDraft: published, but its topic is not, so nobody sees it.
	TopicDraft           bool
	ID                   int64 // 0 for a new task
	Version              string
	Status               string
	Slug                 string
	TopicID              int64
	Topics               []TopicChoice
	Difficulty           int
	TitleUK, TitleEN     string
	SummaryUK, SummaryEN string
	BodyUK, BodyEN       string
	StepsUK, StepsEN     string
	Connection           string
	Questions            []QuestionRow
	Hints                []HintRow
	Checks               []CheckLine
	Errors               map[string]string
	Banner, Kind         string
	Flash                string
	Solvers              int
	Author               string
	Created, Updated     string
	Admin                bool
	SlugLocked           bool
	TitleForHeading      string
	TotalPoints          int
	Files                []FileRow
	FilesEditable        bool
	// Preview is set when the form comes back with the text rendered; nothing is saved.
	Preview                        bool
	PreviewBodyUK, PreviewBodyEN   string
	PreviewStepsUK, PreviewStepsEN string
}

// QField is the name of a field of question n.
func QField(n int, name string) string { return "q." + strconv.Itoa(n) + "." + name }

// HField is the name of a field of hint n.
func HField(n int, name string) string { return "h." + strconv.Itoa(n) + "." + name }

// AdminArticle is a line of the list of articles.
type AdminArticle struct {
	ID                          int64
	Title, Topic, Track, Status string
	Author, Updated             string
	Tasks                       int
	Fallback                    bool // the title is in the other language
}

// AdminArticles is the list of articles with its filter and page.
type AdminArticles struct {
	Rows                 []AdminArticle
	Total, Page, Pages   int
	Query, Status, Track string
	Author               string
	Admin                bool
	PrevURL, NextURL     string
	Filtered             bool
	Flash                string
}

// LinkRow is a task named in the article form.
type LinkRow struct {
	ID            int64
	Title, Status string
}

// ArticleForm is the form of an article.
type ArticleForm struct {
	// TopicDraft: published, but its topic is not, so nobody sees it.
	TopicDraft       bool
	ID               int64 // 0 for a new article
	Version          string
	Status           string
	Slug             string
	TopicID          int64
	Topics           []TopicChoice
	TitleUK, TitleEN string
	BodyUK, BodyEN   string
	QuizUK, QuizEN   string
	QuizProblem      string    // where the test is wrong
	Links            []LinkRow // linked now: each is a checked box
	Choices          []LinkRow // tasks that may be added
	Checks           []CheckLine
	Errors           map[string]string
	Banner, Kind     string
	Flash            string
	Author           string
	Created, Updated string
	Admin            bool
	SlugLocked       bool
	TitleForHeading  string
	CanDelete        bool
	// Preview is shown when the person asked for one: the text is rendered, not saved.
	Preview              bool
	PreviewUK, PreviewEN string // HTML made by the server from the text
	MinutesUK, MinutesEN int
	PublicURL            string // where a published article is read
	Images               []ImageRow
	ImagesEditable       bool
}

// FileRow is a file of a task in the form.
type FileRow struct {
	ID                int64
	Name, Size, Added string
}

// ImageRow is a picture of an article in the form.
type ImageRow struct {
	ID                       int64
	URL, Type, Size, Snippet string
	Used                     bool // the text already refers to it
}

// UserRow is a line of the list of accounts.
type UserRow struct {
	ID                 int64
	Handle, Role       string
	Active, MustChange bool
	Created, LastSeen  string
	Solves             int
}

// AdminUsers is the list of accounts.
type AdminUsers struct {
	Rows               []UserRow
	Total, Page, Pages int
	Query, Role, State string
	PrevURL, NextURL   string
	Filtered           bool
	Flash              string
}

// UserEvent is a line of the history of an account.
type UserEvent struct{ At, Actor, Text string }

// AdminUser is the page of one account.
type AdminUser struct {
	ID                                 int64
	Handle, Role                       string
	Active, MustChange, Self           bool
	Created, Updated, LastSeen         string
	Sessions, Solves, Points, Attempts int
	Tasks, Articles                    int
	GroupID                            int64 // 0: in no group
	Group                              string
	History                            []UserEvent
	ShowStudy                          bool
	Solved                             []SolveRow
	Reading                            []ReadingRow
	Flash, Banner, Kind                string
	RoleChoice, Confirm                string // what was typed, shown again on a refusal
}

// UserForm is the form of a new account.
type UserForm struct {
	Handle, Role string
	Errors       map[string]string
	Banner, Kind string
}

// UserSecret is the page that shows a temporary password, once.
type UserSecret struct {
	ID       int64
	Handle   string
	Role     string
	Password string
	Created  bool // a new account, otherwise a reset
}

// AuditRow is a line of the journal.
type AuditRow struct {
	ID                               int64
	At, Actor, ActorURL              string
	Action, Label, Target, TargetURL string
	Summary                          string
}

// AuditChoice is a kind of action offered in the filter.
type AuditChoice struct{ Value, Label string }

// AuditDetail is one piece of metadata of an entry.
type AuditDetail struct{ Key, Value string }

// AdminAudit is the list of entries.
type AdminAudit struct {
	Rows                  []AuditRow
	Total, Page, Pages    int
	Actor, Action, Target string
	TargetID, From, To    string
	Actions               []AuditChoice
	PrevURL, NextURL      string
	Filtered              bool
}

// AdminAuditEvent is the page of one entry.
type AdminAuditEvent struct {
	Row       AuditRow
	Time      string
	ActorGone bool
	Details   []AuditDetail
}

// AttemptsChoice is a task offered in the filter.
type AttemptsChoice struct{ Value, Label string }

// AttemptsRow is a question and its wrong answers.
type AttemptsRow struct {
	Number                  int
	Prompt, Task, TaskURL   string
	Attempts, Users, Solves int
	Per, Last               string
}

// AttemptsBar is a day of the curve; the height is a percentage of the highest day.
type AttemptsBar struct {
	X, Height, Attempts, People int
	Day                         string
}

// AttemptsPerson is a person with many wrong answers.
type AttemptsPerson struct {
	URL, Handle         string
	Attempts, Questions int
}

// AdminAttempts is the page of wrong-answer statistics.
type AdminAttempts struct {
	Admin                         bool
	From, To, Task, User, Sort    string
	UserMissing, Filtered         bool
	Attempts, People, Tasks       int
	Total, Page, Pages, Retention int
	MostPerDay, BarsWidth         int
	TaskChoices                   []AttemptsChoice
	Rows                          []AttemptsRow
	Bars                          []AttemptsBar
	TopUsers                      []AttemptsPerson
	SortLinks                     map[string]string
	PrevURL, NextURL              string
}

// PreviewInfo marks a page that is shown "as a student": it is made from the
// editor's copy, only reads, and links back to the editor.
type PreviewInfo struct {
	EditURL string
	Status  string // of the task or the article: draft, published or archived
}

// LibraryRow is a file or a picture of the library.
type LibraryRow struct {
	Kind                      string
	ID                        int64
	Name, Format, Size, Date  string
	Uploader, UploaderURL     string
	Parent, ParentURL, Status string
	ViewURL                   string
	Thumb                     bool
	Lock                      string // why it cannot be removed; empty when it can
}

// AdminLibrary is the page of the library.
type AdminLibrary struct {
	Rows                []LibraryRow
	Query, Type, Sort   string
	Total, Page, Pages  int
	Files, Images       int
	FileSize, ImageSize string
	Filtered            bool
	Banner, Flash       string
	SortLinks           map[string]string
	PrevURL, NextURL    string
}

// StorageFile is a stored file that has no record.
type StorageFile struct {
	Name, Size, Date string
	Temp             bool
}

// StorageProblem is a record whose file is missing.
type StorageProblem struct {
	Kind, Reason string
	ID           int64
}

// AdminStorage is the page of the file storage. Ran is "", "check", "clean" or "verify".
type AdminStorage struct {
	MinAge                              int // hours
	Ran                                 string
	Busy, Refused                       bool
	Scanned, Referenced, Young, Foreign int
	Orphans, StaleTemp, Removed, Failed int
	OrphanSize, RemovedSize             string
	Listed                              []StorageFile
	Checked, Problems                   int
	Missing                             []StorageProblem
	More                                int
}

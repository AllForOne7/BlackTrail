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
	ID               int64 // 0 for a new article
	Version          string
	Status           string
	Slug             string
	TopicID          int64
	Topics           []TopicChoice
	TitleUK, TitleEN string
	BodyUK, BodyEN   string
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
	History                            []UserEvent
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

# note for agents

If you are told to take a task from here it is important to:

- implement the task
- do a static analysis of your work for security issues or bugs
- fix any security issues or bugs found
- make a relevant commit to the repo
- when the task is done mark the task heading and body with `--` at the start and end

# --task 1--
--When you push control K, it should open a modal window with list with the projects in it, and you can select with the enter key and then push it into it makes you switch to that project. you could also filter by typing while you are selecting. then it  goes to a project page and it shows all the components for that project.--

# --task 2--
--We should be able to use drag and drop on the cards to move them around and reorder them.--

# --task 3--
--Pushing control and P, it should switch you to the projects page, where you can see all the project cards and thire colours.  Clicking on a project card takes you into the project page which shows all of the components on cards.
when push ctrl N on projects page it will creata anew project.
when on the project page the whole page should be the color of the project. or just the header, allow this to an editable setting.--

# task 4
There should be a normal menu bar at the top of the window with a normal file menu with quit inside it and a top level) projects menu that has new and list. Clicking on the list takes you to the project page, clicking on the new button opens a modal that allows you to enter the name of a project and select a color for it. 

# --task 5--
--Pushing control and backslash should hide and show (toggle) the sidebar.--

# --task 6--
--The add new component should be just a text box for the path, and then you can edit the other settings later. The editing of the path should be as helpful to the user as possible with a fuzzy find input box that does a fuzzy find on the home directory. as you're typing the also select in the fuzzy finder.--

# --task 7--
--Add a new compoennent fancy button that starts in a directed graph that you can jump through each level of folders. eg. From the home directory you could see just the immediate folders that are in the home directory in a graph around the home to as a node. one of the folders is called Documents so clicking that takes you into the documents fodler now showing the Docmeunts folder as the center node with the immudiate child folders of documents now sshown in the circle graph. the nodes should be quite large to be easily clickable and visible.
it should be able to be switched to by a tab in the bottom of the new compentent window. the new compentnet window will remember what you used last and change the default tab setting.--

# --task 8--
--Projects should also be able to be assigned to projects, so they become sub projects.--

# --task 9--
--I should be able to push escape to quit out of any of the modals in the app.
CTRL+N should open create a new component window.
pushing tab opens the project list for fuzzy selection and pushing enters sets the project of the new compoentent.
when in a project it shoudl default to that project.--

# --task 10--

--increase the text size by 50% and then add a zoom slider in the settings that allows 
you to change text size. At our new size of 50% larger text, the puts us (default) in
middle of the slider.
The new project and new component text entry/fuzzy find menus should have larger text.--

# --task 11--
--Remove the folder graph tab (task 7) from the new component dialog, it doesn't work in that small space.
Instead copy the folder graph to its own page for browsing the home dir. Right clicking a node opens a
modal with buttons: create component here, open terminal, open folder, open in editor.
Clicking the centre (current) dir goes up, and so does backspace.--



# --task 12--

--on the edit compentn modal we dont need to show a list of foledrs undernaeth the path entry.--


# --task 13--

--when double clicking on a node in the page graph, it should open a modal. the modal should have buttons on it like
open terminal, open folder, edit, copy path etc--

# --task 14--

--when TAB is pushed on CTRL+K modal shoudl take you to teh project page. CTRL P currently takes you to the
projcets page but now CTRL+K, TAB does that. CTRL+P should be used to fuzzy select compoentents, and pushing
enter will open the component modal.--

# --task 15--

--Ctrl Shift P should open a fuzzy select menu with the different views (Projects, Cards, Graphs, Foledrs, Settings)--

# --task 16--

--add a Projects button to the top right view buttons--


# --task 17--

--the compoentnt modal should be better. it should be a grid with larger buttons on it. each button has a (muted, small) letter on
it so pushing the key  will trigger that button.--

# task 18

I should be able to drag cards onto a project in order to change the project of a card to that project. 


# --task 19--

--When on the graph view you should be able to push space to toggle a letter appear inside the node. while in this mode
pushing the corresponding key or letter will select the node.--

# --task 20--

--when a node is selected (clicking it once can select it) it should get action buttons appear floating above it, clikcing 
on these would do the action (open folder, termnal etc), but also each has a key assigned, so pushing that key while
this menu is open will also do the associated action.--

# --task 21--

--projects should be linked to subprojects in the graph mode.--

# --task 22--

--On CTRL+K projets menu it if you enter a projcet that doesn't exist, it should indicate that pushng enter
would create a new project with that name. and pushing enter should create a project with that name.--

# --task 23--

--the terminal should not use zellij, it should insted spawn tmux but it should name the tmux session with a unique ID
and then it will always use that ID so as long as we dont reboot the tmux session is persisent.--

# --task 24--
--the compoentents should be show on the left sidebar in alphabetical oredr and correct heirarcy.--

# --task 25--

--there should be a right hand pane/drawer that is like the context drawer. it shoudl be togglable with CTRL+/ and it should show
notes, tasks, agent tasks, research tasks, reminders and a "wiki page" that is a freeform text box where i can enter markdown. (each is collapsibl)
if you are on the project page it shows it for the project. until you click on a card then ti shows the one for the card. 
when a node is clicked once or selected the right sidebar could change to be context for that node and pop out.--

# --task 26--

--on the graph view pushing ctrl+space should open a modal with a text field that filters thru the nodes and pushing enter
selectss and centers it--

# --task 26a--

--when in the graph view, pushing CTRL+P to select a component should select and cneter it in the grpah view instead of showing
the modal as normal.--

# --task 27--

--on the graph page it should have an absolute mode settable in teh settings. this mean each node does not move by itself.
it can be moved by the mouse to a coordinate and it should always be at that coordinate, even across program restarts.--

# --task 28--

--in the graph mode double clicking a project shows just that project so double clicking on empty sapce should show all
projects again--

# --task 29--

--from task 20, opening the graph node action menu has a bit of a delay on it. wouldbe better if it was faster. it would also look
better if the buttons would be in a 2 rows of 3 or 2 rows of 4 grid and look like they are hovering, so no/transparent background 
on the element they are in, while having spacing. the buttons should have a left and right sections. The left section is small. 
And it has a single character, which is the hotkey in it - It should be a lighter shade of grey and have a darker text colour. 
The right hand side of the button should show the normal button text and icon, as it does currently.--

# --task 30--

--when the right hnad context drawer/pane is selected you sould be able to push a hot key to add things, eg. n to add a note. r
to add a reminder, t to add a task, x to add research, a to add agent task.--

# --task 31--

--allow drag and drop of folders from things like cosmic-files into the app. detect where it is dropped, if it is dropped onto
a project node in the graph view, then it should be created and assigned to that project. if it is dropped onto empty space in
the graph view then it should be created with no projcet assigned.--

# --task 32--

--in the graph view it when dragging a component node , the project nodes should have a halo activated around them, like a transparent
circle around the project node that is the same colour as the project. if a component or project is dragged into this halo then it
should be [re]assigned to that project. a project node that is dragged does not get the halo.--

# task 33

there should be a statement of work (SoW) feature on components. this can be pasted in as json or created manually. it has a description
multiple phases (each with a description), and each phase has tasks. the tasks can be marked as ignored by the user or moved to other
phases with drag and drop.

# task 34

when a new statement of work entry form is opened, it should have a Button that provides a prompt for a AI model to turn a markdown
document into a statement of work JSON payload that is compatible with this application (so the JSON schema is specfied there).  this
can be viwed by the user and optinally copied to be pasted into the agent chat.

# task 35

When you are in a component, or have a component selected, you can filter/choose various different views like tasks, agent tasks,
reminders, notes, reminders and research tasks. for now just show a placeholder modal when these are selected.

# --task 36--

--after creating a new project from he graph page it should pop up on the graph as a new node instaed of
taking you to the project page.--

# --task 37--

--if the graph mode is absolute and you drag a project node into a project halo (too add it to the group), after adding it
the project node position should not change so it goes back to where it was, now with a new link--

# --task 38--

--the enter key should work on all buttons.--

# task 39

I should be able to select multiple nodes by dragging a selection box around them for the purpose of
moving them around as one.

# --task 40--

--right click dragging on a project should move the project and all its nodes at the same time--


# --task 41--

--on the graph page the modal should change so that T opens the embedded terminal page for the
compentent with SHIFT+T opening the OS terminal.--


# --task 42--

--compoentents shoudl have their own page. it should have the title at the top n large lettering
with the full path shown, with a copy button next to it. 

it should have the style of the modal from the graph page under the title, but the buttons are 
dim with a note saying push CTRL+T to unlock, at which point they light up and you can push
the key binding to run the action.

it should show the agents tasks, tasksl nots, reasearch taks, reminders in cards in a 2x3 grid
with the wiki page rendered below it. double cliicking on the wiki page changes the element to
a text area to edit the wiki.--

# --task 43--

--the context sidebar should deconflict its hotkeys with eth modal. when the modal is shown and
has focus it should have the sidebars hotkeys on it so that the sidebar can still receive hot
key signals while the modal is shown.--

# --task 44--

--the embedded terminal page should be able to have multiple tabs across the top.--


# --task 45--

--the theme is too bright. add 3 some themes incluing one that makse the background of the app
black, including some elements (i don't know if they just use transparent to show the bg
throught it right now or not but that is prerfeable to making every element balck).--

# --task 46--

--on the modal the a button (a or SHIFT+A if it is not yet taken) should open a list of agent tasks in a modal
and from here you can filter and select a task with the arrow keys pushing enter will start
the configured agent (as per settings - eg.g claude-code)  and give it the WD and the text of
the agent task. this will be spawned in a tmux session in componetns terminal page on a new tab.
(or the user can configure in the settings to open it in a OS terminal)--

# --task 47--

--the graph quick selector feature with the spacebar should not use capitalized letters unless
it is referncing that the user pushes the shift button to do a capital letter.--

# --task 48--

--on the components page after unlock actions with ctrl+T , andpush the hotkey (e.g. T), after that
the things should lock again.--

# --task 49--

--a list of running termnals needs to be shown and if they are running something or not. pushing CTRL+T
will open that list as a modal that is serachable and selecting the terminals. with a terminal selected
the enter key takes you to that terminal or you can push x to kill the terminal and any process its
running or b to start an new terminal in the same dir. the terminals in the list should show the
pwd and the running process (if easily possible).--

# --task 50--

--when creating a component from the folders page, we don't need to be taken the compenents page,
just show a toaster that says it was created.--

# --task 51--

--should be able to draw and resize boxes on the graph mode. they should only have a 4px stroke 
transparent and white
and able to be given a name.  it can then be moved and resized. it does not interact with the
nodes it is just a visual device to represent some nodes as different from others. it should not
prevent clicking on nodes that are within it. the nodes should be "on top" when you are clicking.--

# --task 52--

--the folder view should push back further in the timeline with 3 years the max and 1 year ago and
and 2 years ago with 6 month bands.--


# --task 53--

--the remove button on the graph modal should turn red and say Really? when it is actioned.
push enter confirm or escape or backspace to cacnel. this is instaed of the confirm dialog.--

# --task 54--

--when i selcet to the go to the embedded terminal it grabs my cursor straight away. would be
better to require me to push TAB to jump into the terimnal. i may just be going to check on
terminal progress and want to keep CTRL+SHIFT+P so i go back to a different view. we could
also make it so while TAB jumps you into the terminal, b goes back to the page you came from.--

# task 55

need to deal with the task of renaming folders. thus we should be able to rename a compoenetns path
to the new folders name and have everything still work.

# task 56

there shoudl be another view called Terminals in the buttons at the top right. this should go to
a new page called terminals and shows all running terminals on it.

# task 57

if possible to pass a model and effort to the claude-code when doing an agent task. we should
allow that. have sonnet 4.8 and 5.5 and opus 4.8 and 5.5, with the effort slider. the available
models and effort levels including default should be configurable in the settings. bear in mind
we will add support for chatgpt and local models later.

# task 58

should be able to detach an embedded terminal and then spawn an OS terminal that attaches to
that session.

# --task 59--

--pushing CTRL+R should open a list of research tasks like we do for agent tasks. these are to be
provided to an agent with some surrounding context.  Pushing enter on these will give a pre-run
dialog that has checkboxes that tell the agent to save the results to a dark mode PDF slideshow
and/or a markdown document.  completing this dialog means the task is then passed to claude-code
in an embedded terminal. the text provided to it should be "Do a research task. ${TEXT}. Provide
the results in a markdown file and in a dark mode PDF slideshow."--

# task 60

the reasearch task should be able to link directly to the markdown and/or pdf created by the
research task.

# task 61

agent and research taks could also try to determine if they are complete by the presence one
of the reasearch artifacts or perhaps by getting the agent to stroke a specifically named UDS
in /tmp.

# task 62

dragging a folder onto a project in the graph page doesn't not work.

# --task 63--

--on the component page the copy button should be right next to the path.
and we dont need to have copy path in the actions.--

# --task 64--

--on the component page, part layout is currently 3 cols in 2 rows. i want
the README.md from the project roots to be rendered and displayed across
the first two columns. all the cards currently in the 2x3 grid should
move to be veritcally stacked in the 3rd column. reminders should be at 
the top. then notes. the overiew card can go.--

# --task 65--

--there should be a agent tasks page, resarch tasks page, tasks page and
reminders page linked by the CTRL+SHIFT+P menu and as buttons in the top right.
these should show the tasks/remidners etc across all components in a table.
each should show the project and component its in, with the correct coloring.--

# --task 66--

--there should be a terminals page, linked to from the top right buttons 
and the ctrl+shift+p menu. this should show all running embedded terminals 
along with the component and project. if its currently active. ordered by
the last time the terminal was componentve, with the newest ones at the top.--

# --task 66--

--there should be a terminals page, linked to from the top right buttons 
and the ctrl+shift+p menu. this should show all running embedded terminals 
along with the component and project. if its currently active. ordered by
the last time the terminal was active, with the newest ones at the top.--

# task 67

the program shoudl be able to be called from claude-code and codex hooks to
indicate a job is done or needs help. this will help set a correct format
or status on agent and research tasks sent to claude.

# task 68

each component shoudl have a research page to hold research about it.
this could be PDFs or markdown files or any other file. it could take files
dragged and dropped from a cosmic-files window. these will be linked the
files not saved to projectboards data folder. the artifacts from research
tasks should be linked here too so we can see what research tasks produced
what artifacts. clicking on documents like PDFs will open with xdg-open but
markdown files can be rendered inline and should be shown in a modal not as
wide as the program but typical page width, with a scrollbar if needed.

# task 69

when the mouse is over a code block in a renderd markdown document the scroll
wheel stops working altogther, i guess it is thinking it may need to scroll on
the code block but finds no scroll needed there and then drops the event.

# task 70

the cards on the right column each need to be 1.5x as high

# --task 71--

--on the agent tasks table only the direct project parent need to be shown. the
text of the task should be given a bit more space and there should be a play
button that will send it to claude.--

# task 72

on the component page, if the component currently has active terminals they
should be shown in a card at the top of the right hand column.

# task 73

the cards on the component page seem to have a min height. but they should be
able to be pretty small if its just the title and the text entry. so the space
in the middle should collapse.

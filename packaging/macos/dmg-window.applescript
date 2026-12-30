-- How the window of the DMG opens: see dmg.sh. The places are those that dmg-window.swift draws for.
on run {volume}
	set theVolume to POSIX file volume as alias
	tell application "Finder" to tell item theVolume
		open
		set theWindow to container window
		set current view of theWindow to icon view
		set toolbar visible of theWindow to false
		set statusbar visible of theWindow to false
		set pathbar visible of theWindow to false
		-- With the bar of its title, which is not of the picture.
		set bounds of theWindow to {200, 160, 840, 588}
		set theOptions to icon view options of theWindow
		set arrangement of theOptions to not arranged
		set icon size of theOptions to 128
		set text size of theOptions to 13
		set background picture of theOptions to file ".background:window.tiff"
		set position of item "Agent Desk.app" to {172, 206}
		set position of item "Applications" to {468, 206}
		update without registering applications
		delay 1
		close
	end tell
end run

import XCTest

/// Uses the app as a person would. The simulator's copy of afv knows the token ops_demo, which opens
/// the made-up vaults of demo_ios.go; every other token goes to 1Password. `-noLock` leaves out Face ID
/// and the passcode, which a simulator does not have; `-reset` starts logged out.
final class AfvUITests: XCTestCase {
    private let app = XCUIApplication()

    override func setUp() { continueAfterFailure = false }

    override func tearDown() {
        if let run = testRun, run.failureCount > 0 { shot("FAIL-" + name.filter { $0.isLetter || $0.isNumber }) }
    }

    private func shot(_ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["SHOTS_DIR"] else { return }
        try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".png"))
    }

    private func pause(_ seconds: TimeInterval) { RunLoop.current.run(until: Date().addingTimeInterval(seconds)) }

    @discardableResult
    private func see(_ part: String, _ wait: TimeInterval = 30, line: UInt = #line) -> XCUIElement {
        let found = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", part)).firstMatch
        XCTAssertTrue(found.waitForExistence(timeout: wait), "no “\(part)” on screen", line: line)
        return found
    }

    private func button(_ label: String, line: UInt = #line) -> XCUIElement {
        let found = app.buttons[label].firstMatch
        XCTAssertTrue(found.waitForExistence(timeout: 20), "no button “\(label)”", line: line)
        return found
    }

    private func launch(reset: Bool) {
        app.launchArguments = ["-noLock"] + (reset ? ["-reset"] : [])
        app.launch()
    }

    private func type(_ text: String, into field: XCUIElement, line: UInt = #line) {
        XCTAssertTrue(field.waitForExistence(timeout: 20), "no field", line: line)
        field.tap()
        // The keyboard's lesson lies over the keys the first time.
        let lesson = app.buttons["Continue"]
        if app.keyboards.firstMatch.waitForExistence(timeout: 5), lesson.exists { lesson.tap() }
        field.typeText(text)
    }

    private func connect() {
        launch(reset: true)
        type("ops_demo\n", into: app.secureTextFields.firstMatch)
        see("Harbour Post", 60)
    }

    func test1WrongTokens() {
        launch(reset: true)
        see("Connect 1Password")
        shot("01-connect")
        let token = app.secureTextFields.firstMatch
        type("hello\n", into: token)
        see("starts with ops_.")
        // A secure field starts over when it is entered again.
        type("ops_AAAA\n", into: token)
        see("1Password: ", 120)
        shot("02-refused")
        app.swipeUp()
        button("Licenses").tap()
        see("MIT License")
        button("Done").tap()
    }

    func test2OneItem() {
        connect()
        see("Up to date")
        shot("10-list")
        type("post", into: app.textFields.firstMatch)
        XCTAssertFalse(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'Bakery'")).firstMatch.exists)
        see("Harbour Post").tap()
        see("sam@example.com")
        see("one-time password")
        pause(1)
        shot("11-item")
        XCTAssertFalse(app.staticTexts["correct-horse-battery"].exists, "a secret shows by itself")
        button("Show password").tap()
        see("correct-horse-battery")
        shot("12-shown")
        button("Hide password").tap()
        see("••••••••").tap()
        see("password copied for one minute")
        pause(3)
        XCTAssertFalse(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'side door'")).firstMatch.exists, "the note shows by itself")
    }

    func test3ChangesAndLock() {
        connect()
        see("Bakery").tap()
        button("Change password").tap()
        button("Generate a new one").tap()
        button("Generate").tap()
        pause(3)
        button("Show password").tap()
        pause(2)
        XCTAssertFalse(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'rye-and-salt'")).firstMatch.exists, "the password did not change")
        shot("20-generated")
        button("Back").tap()

        button("New login").tap()
        button("Save to 1Password").tap()
        see("Give it a title.")
        type("Library", into: app.textFields["Title"])
        type("reader@example.com", into: app.textFields["Username or email"])
        shot("21-new")
        button("Save to 1Password").tap()
        see("Library")
        pause(1)
        shot("22-list")

        button("More").tap()
        button("Lock now").tap()
        // Without the lock the vault opens again by itself.
        see("Library")
        app.terminate()
        launch(reset: false)
        see("Library")
        button("Update from 1Password").tap()
        see("Up to date")
        button("More").tap()
        button("Log out").tap()
        app.alerts.buttons["Log out"].tap()
        see("Connect 1Password")
        app.terminate()
        launch(reset: false)
        see("Connect 1Password")
    }

    func test4LeavingLocks() {
        connect()
        see("Bakery").tap()
        see("username")
        XCUIDevice.shared.press(.home)
        pause(32)
        app.activate()
        // The item screen went with the lock; the vault then opens on its list.
        see("Harbour Post")
        XCTAssertFalse(app.buttons["Show password"].exists, "it was still open")
    }
}

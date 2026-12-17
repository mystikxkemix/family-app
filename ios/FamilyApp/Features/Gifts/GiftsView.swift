import SwiftUI

/// Gift ideas for the members and other people. The server hides a gift from
/// the person it is for, so a gift for me never shows up here. Shown from the
/// More tab, which owns the NavigationStack.
struct GiftsView: View {
    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL
    @State private var gifts: [Gift] = []
    @State private var status = GiftStatus.idea
    @State private var hasLoaded = false
    @State private var editing: GiftEditor.Target?

    /// One section per person, by name.
    private var sections: [GiftSection] {
        var byKey: [String: GiftSection] = [:]
        for gift in gifts where gift.status == status {
            let key = gift.forUserId ?? "name:" + (gift.forName ?? "").lowercased()
            if byKey[key] == nil {
                byKey[key] = GiftSection(id: key, name: recipientName(gift), gifts: [])
            }
            byKey[key]?.gifts.append(gift)
        }
        return byKey.values.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    var body: some View {
        List {
            Section {
                Picker("Status", selection: $status) {
                    ForEach(GiftStatus.allCases) { status in
                        Text(status.title).tag(status)
                    }
                }
                .pickerStyle(.segmented)
                .accessibilityIdentifier("status.picker")
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }

            ForEach(sections) { section in
                Section("For \(section.name)") {
                    ForEach(section.gifts) { gift in
                        GiftRow(gift: gift)
                            .contentShape(Rectangle())
                            .onTapGesture { editing = .edit(gift) }
                            .swipeActions(edge: .leading) { statusActions(gift) }
                            .swipeActions(edge: .trailing) {
                                Button("Delete", systemImage: "trash", role: .destructive) { delete(gift) }
                            }
                            .contextMenu {
                                statusActions(gift)
                                if let link = URL(string: gift.url), !gift.url.isEmpty {
                                    Button("Open link", systemImage: "safari") { openURL(link) }
                                }
                                Button("Delete", systemImage: "trash", role: .destructive) { delete(gift) }
                            }
                    }
                }
            }
        }
        .readableContentWidth()
        .navigationTitle("Gifts")
        .overlay {
            if hasLoaded && sections.isEmpty {
                ContentUnavailableView {
                    Label("No gifts here", systemImage: "gift")
                } description: {
                    Text("Add a gift idea for someone. It stays hidden from them.")
                }
            }
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add", systemImage: "plus") { editing = .create }
                    .accessibilityIdentifier("toolbar.add")
                    .keyboardShortcut("n", modifiers: .command)
            }
            ToolbarItem(placement: .secondaryAction) {
                WideRefreshButton { await load() }
            }
        }
        .sheet(item: $editing) { target in
            GiftEditor(target: target) { await load() }
        }
        .refreshable { await load() }
        .task { await load() }
        .onFamilyDataChanged { await load() }
    }

    /// The next statuses of a gift (swipe from the leading edge, long-press menu).
    @ViewBuilder
    private func statusActions(_ gift: Gift) -> some View {
        if gift.status == .idea {
            Button("Mark bought", systemImage: "bag") { setStatus(gift, .bought) }
                .tint(.green)
                .accessibilityIdentifier("gift.bought")
        }
        if gift.status != .given {
            Button("Mark given", systemImage: "gift") { setStatus(gift, .given) }
                .tint(.purple)
                .accessibilityIdentifier("gift.given")
        }
        if gift.status != .idea {
            Button("Back to ideas", systemImage: "arrow.uturn.backward") { setStatus(gift, .idea) }
                .tint(.orange)
                .accessibilityIdentifier("gift.idea")
        }
    }

    /// The member's name, the free name, or "Someone" for a member who left.
    private func recipientName(_ gift: Gift) -> String {
        if let forUserId = gift.forUserId {
            return session.memberName(id: forUserId)
        }
        return gift.forName ?? String(localized: "Someone")
    }

    private func load() async {
        await session.run { api in
            gifts = try await api.get("gifts")
            hasLoaded = true
        }
    }

    private func setStatus(_ gift: Gift, _ newStatus: GiftStatus) {
        Task {
            await session.run { api in
                let updated: Gift = try await api.patch("gifts/\(gift.id)", ["status": .string(newStatus.rawValue)])
                if let index = gifts.firstIndex(where: { $0.id == updated.id }) {
                    withAnimation { gifts[index] = updated }
                }
            }
        }
    }

    private func delete(_ gift: Gift) {
        gifts.removeAll { $0.id == gift.id }
        Task { await session.run { api in try await api.delete("gifts/\(gift.id)") } }
    }
}

/// The gifts for one person.
private struct GiftSection: Identifiable {
    let id: String
    let name: String
    var gifts: [Gift]
}

private struct GiftRow: View {
    let gift: Gift
    @Environment(AppSession.self) private var session

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(gift.title).font(.headline)
                if !gift.note.isEmpty {
                    Text(gift.note)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
                if !gift.occasion.isEmpty {
                    Label(gift.occasion, systemImage: "calendar")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                if let host = URL(string: gift.url)?.host(), !gift.url.isEmpty {
                    Label(host, systemImage: "link")
                        .font(.caption)
                        .foregroundStyle(.tint)
                        .lineLimit(1)
                }
                if let boughtBy = gift.boughtBy {
                    Label("Bought by \(session.memberName(id: boughtBy))", systemImage: "bag")
                        .font(.caption)
                        .foregroundStyle(.green)
                        .accessibilityIdentifier("gift.boughtBy")
                }
            }
            Spacer(minLength: 0)
            if let price = GiftPrice.text(cents: gift.priceCents, currency: gift.currency) {
                Text(price)
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 4)
    }
}

/// Prices are sent in cents and shown in the currency units.
enum GiftPrice {
    static func text(cents: Int?, currency: String) -> String? {
        guard let cents, cents > 0 else { return nil }
        return (Decimal(cents) / 100).formatted(.currency(code: currency))
    }

    /// "12,50" or "12.50" → 1250. Nil when the text is not a positive number.
    static func cents(from text: String) -> Int? {
        let cleaned = text.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: ",", with: ".")
        guard let value = Decimal(string: cleaned, locale: Locale(identifier: "en_US_POSIX")), value >= 0 else {
            return nil
        }
        var cents = value * 100
        var rounded = Decimal()
        NSDecimalRound(&rounded, &cents, 0, .plain)
        return NSDecimalNumber(decimal: rounded).intValue
    }

    /// 1250 → "12.50" in the user's format, for the editor.
    static func editText(cents: Int?) -> String {
        guard let cents, cents > 0 else { return "" }
        return (Decimal(cents) / 100).formatted(.number.precision(.fractionLength(0...2)).grouping(.never))
    }
}

/// Adds or edits a gift.
struct GiftEditor: View {
    enum Target: Identifiable {
        case create
        case edit(Gift)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let gift): gift.id
            }
        }
    }

    /// Who the gift is for: a member, or someone outside the household.
    enum Recipient: Hashable {
        case member(String)
        case other
    }

    let target: Target
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var recipient = Recipient.other
    @State private var forName = ""
    @State private var title = ""
    @State private var note = ""
    @State private var link = ""
    @State private var price = ""
    @State private var currency = "EUR"
    @State private var occasion = ""
    @State private var isSaving = false

    /// The other members: a gift is never for myself.
    private var otherMembers: [User] {
        (session.me?.members ?? []).filter { $0.id != session.me?.user.id }
    }

    private var isValid: Bool {
        let hasRecipient = recipient != .other || !forName.trimmingCharacters(in: .whitespaces).isEmpty
        let priceIsValid = price.trimmingCharacters(in: .whitespaces).isEmpty || GiftPrice.cents(from: price) != nil
        let currencyIsValid = currency.count == 3 && currency.allSatisfy(\.isLetter)
        return hasRecipient && !title.trimmingCharacters(in: .whitespaces).isEmpty && priceIsValid && currencyIsValid
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("For", selection: $recipient) {
                        ForEach(otherMembers) { member in
                            Text(member.displayName).tag(Recipient.member(member.id))
                        }
                        // A member who left the household: keep the current choice.
                        if case .member(let id) = recipient, !otherMembers.contains(where: { $0.id == id }) {
                            Text(session.memberName(id: id)).tag(recipient)
                        }
                        Text("Someone else").tag(Recipient.other)
                    }
                    .accessibilityIdentifier("gift.for")
                    if recipient == .other {
                        TextField("Their name", text: $forName)
                            .textContentType(.name)
                            .accessibilityIdentifier("gift.forName")
                    }
                }
                Section {
                    TextField("Title", text: $title)
                        .accessibilityIdentifier("editor.name")
                    TextField("Note (size, color...)", text: $note, axis: .vertical)
                        .lineLimit(2...6)
                    TextField("Link (optional)", text: $link)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section {
                    HStack {
                        TextField("Price (optional)", text: $price)
                            .keyboardType(.decimalPad)
                            .accessibilityIdentifier("gift.price")
                        TextField("Currency", text: $currency)
                            .textInputAutocapitalization(.characters)
                            .autocorrectionDisabled()
                            .multilineTextAlignment(.trailing)
                            .frame(maxWidth: 80)
                            .onChange(of: currency) { _, newValue in
                                let upper = String(newValue.uppercased().prefix(3))
                                if upper != newValue { currency = upper }
                            }
                    }
                    TextField("Occasion (birthday, Christmas...)", text: $occasion)
                }
            }
            .navigationTitle(isNew ? "New gift" : "Edit gift")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled(!isValid || isSaving)
                }
            }
            .onAppear(perform: fill)
        }
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private func fill() {
        switch target {
        case .create:
            recipient = otherMembers.first.map { .member($0.id) } ?? .other
        case .edit(let gift):
            if let forUserId = gift.forUserId {
                recipient = .member(forUserId)
            } else {
                recipient = .other
                forName = gift.forName ?? ""
            }
            title = gift.title
            note = gift.note
            link = gift.url
            price = GiftPrice.editText(cents: gift.priceCents)
            currency = gift.currency
            occasion = gift.occasion
        }
    }

    private func save() {
        isSaving = true
        var url = link.trimmingCharacters(in: .whitespaces)
        if !url.isEmpty && !url.contains("://") { url = "https://" + url }
        var body: JSONBody = [
            "title": .string(title),
            "note": .string(note),
            "url": .string(url),
            "currency": .string(currency),
            "occasion": .string(occasion),
        ]
        // Send only one of the two: it also switches the recipient on edit.
        switch recipient {
        case .member(let id): body["forUserId"] = .string(id)
        case .other: body["forName"] = .string(forName.trimmingCharacters(in: .whitespaces))
        }
        // 0 removes the price on edit.
        let cents: Int = GiftPrice.cents(from: price) ?? 0
        if cents > 0 || !isNew {
            body["priceCents"] = .int(cents)
        }
        Task {
            let saved = await session.run { api in
                switch target {
                case .create:
                    let _: Gift = try await api.post("gifts", body)
                case .edit(let gift):
                    let _: Gift = try await api.patch("gifts/\(gift.id)", body)
                }
            }
            isSaving = false
            if saved {
                await onSave()
                dismiss()
            }
        }
    }
}

---
title: Data Model
nav_order: 3
has_children: false
---

# Data Model

## Contacts

Contacts are the core of Meerkat CRM and represent people from your network. Use **circles** to group your contacts (e.g. Business, Friends, Bowling Group). 

When creating a contact you can optionally create a birthday reminder. This simply adds a reminder for this contact's birthday. Independently of that you will receive emails (if set up) for all birthdays anyway. 

You can add **custom fields** through the settings menu. These will appear on every contact and can hold any text value. When deleting a custom field the information will still be stored in the database but not be visible. It will reappear when you add the same custom field again.

**Profile pictures** are stored downsized to 400x400px as files together with 48x48px thumbnail files. You upload pictures directly or enter an image URL and have the backend pull it in from the web. Currently JPEG, PNG and HEIC up to 10 MB are supported file formats.

A contact has a **photo gallery** of up to 50 images on its *Photos* tab. The person button below a photo makes it the profile picture and lets you choose the visible part; the photo itself stays whole. A picture you upload as profile picture joins the gallery, and so does a synced or imported one when you replace it. The tab also shows the images of the contact's notes and activities. Merging two contacts keeps the photos of both.

You can **archive** contacts to hide them from the contact list and the dashboard; the search in the header still finds them, marked as archived and listed last. Archiving permanently deletes all active reminders for that contact. Notes, activities and relationships are preserved. Archived contacts are still synced via CardDAV (as often you might have phone contacts that you want to keep but do not want them to show up in Meerkat CRM).


## Activities

Use Activities to document events or interactions with one or more contacts (eg.dinner, phone call or meeting). Each activity has a title, date, and can optionally include a description, location, and linked contacts. An activity that spans several days, such as a trip, also takes an **end date** and is then shown as a range (`10.–14.07.2026`). If an activity has at least two linked contacts it appears in the network graph.

Activities appear on each linked contact's detail page in the **Timeline** tab, most recent activities show first.

An activity can carry up to 20 **images**. Pick several at once, drop them on the dialog or paste them, and put them in order with the arrows; a click on an image in a list shows it full size. Notes take images in the same way.

If an activity already exists, for example because you added someone else at the same dinner first, choose **Existing activities** in the **Add Activity** dialog of the contact. You can search for activities and add the contact to several at once.

The global **Activities** page lists every activity across all contacts and offers searching and a date range filter; an activity over several days is found by any of its days.

The **search box in the header** looks through contacts (every text of a contact: names, e-mail addresses, phone numbers, organization and job, addresses, websites, messenger handles, circles, the text fields, the note and your custom fields), the notes of all contacts and the journal, activities (title, description, location) and gifts (title, notes) at once. It suggests the best matches while you type, with the matching text marked and, for a contact, the field it was found in; Enter opens a page with all results, group by group. A contact opens its page, a note the contact it belongs to, a journal note or an activity its list, filtered by what you typed, and a gift the first of its contacts. Contacts in the trash, their notes and the gifts that are for no one else are not found.

The search box of the contact list and the contact pickers look at names, e-mail addresses and phone numbers only.

Searching contacts, activities and notes ignores case and accents and matches the start of each word you type, so `zoe mül` finds `Zoë Müller`, but `ller` does not. The names of people stored only as a relationship (a child without a contact of their own) are matched anywhere, and find the contact they belong to. Phone numbers (`795550` finds `+41795550101`, as long as you type only the number) and text in scripts written without spaces between words (Chinese, Japanese, Korean, Thai, Lao, Khmer, Myanmar, Tibetan) are matched anywhere. While searching, the contact list offers **Best match** as its order. Search terms are cut at 200 characters and 32 words.


## Notes

Notes let you capture free-text information.
All notes attached to a specific contact appear in that contact's timeline. Use them to record things you've learned about a person, conversation highlights or anything you want to remember.
Unassigned notes are not attached to any contact. They are accessible from the Notes page in the main navigation and can be used like a personal journal.


## Reminders

Reminders help you stay on top of important dates and follow-ups. 
Reminders can be one-time or recur on a schedule. Reminders are tied to a specific contact and appear on both the contact's detail page and the dashboard. You can decide wether the reminder should reschule from the completion date (e.g. for a catch-up) or from the original date (e.g. for an anniversary).
The **Stay in Touch** button on a contact's detail page opens a prefilled reminder creation dialog for a quarterly catch-up.

If you enable **Send email notification** on a reminder, you will receive an email when the reminder is due. This requires a valid email address on your account and a configured email channel (Resend or SMTP) on the server.

When a reminder is due, you can complete or skip it. The difference is that selecting **Complete** creates a completion entry on the related contact's timeline while the **Skip** option directly schedules the next reminder occurence (if there is one) without creating a timeline entry. Overdue reminders remain visible until they are completed or skipped though they will not show up in the reminder emails  again.


## Relationships

Relationships let you map connections between contacts. You can select a suggested relationship or enter your own title. 
Relationships can either link to an existing contact or you can enter details manually without creating a dedicated contact. Relationships are shown both on the outgoing contact ("Sister: Eva") as well as on the incoming contact detail page ("Sister of Jon").

## Gifts

Each contact has a **Gifts** tab on its detail page. A gift is one of three things: an **idea** for something to give, a gift you have **given**, or a gift you **received** from the contact. It has a title and, optionally, notes, a link (to a shop page, for example) and a date. The date can be partial: `YYYY`, `YYYY-MM` or `YYYY-MM-DD`.

A gift can belong to several contacts, like an activity: a present for a couple shows on both of their pages, and each names the other. It needs at least one contact. **Mark as given** turns an idea into a given gift, dated the day it was planned for if that day has come, otherwise today.

Merging contacts moves the source's gifts to the target. A contact in the trash keeps its gifts and gets them back on restore; deleting it for good also deletes the gifts that were for no one else. Gifts are part of the data export, are found by the search box in the header, and send `gift.created`, `gift.updated` and `gift.deleted` webhooks.

If you do not use gifts, switch the tab off under **Settings → Contacts → Contact Fields → Tabs**.

## Life Events

Life events are the special dates in a contact's life: an anniversary, a wedding, a graduation, a move. Add one with **Add Life Event** on the contact's **Timeline** tab: pick an event from the list or choose *Custom event* and type your own, and give it a date. The year is optional, and a note can say more.

Life events are shown on the timeline between the notes and activities, by their date; events without a year come last. Click the pencil on an event to change or delete it.

There is no separate Anniversary field: an anniversary is a life event. Anniversaries entered before life events existed were turned into *Anniversary* events. A vCard's `ANNIVERSARY` is kept with the contact and served back unchanged over CardDAV and in the vCard export. A contact that is new from a vCard (a `.vcf` import, or one added on a phone or by contact sync) also gets it as an *Anniversary* life event. So does an existing contact that a `.vcf` import updates, unless it already has that event. After that the two are separate: changing the life event does not change the vCard, and a changed vCard does not change the life event.

## Employment History

Each contact has an **Employment History** tab on its detail page listing past and current jobs. An entry holds an organization, department, job title and role (at least one of them is required), and optionally a start date, end date and notes. Dates can be partial: `YYYY`, `YYYY-MM` or `YYYY-MM-DD`. The end date must not be before the start date or in the future.

An entry without an end date is *current*. Entries are listed most recent first, with current entries on top. Use **End** on a current entry to set its end date to today.

The organization, department, job title and role shown under *General information* (and used in vCard export and CardDAV) are read-only there: they are always taken from the current entry with the latest start date. If no entry is current they are empty. Add, edit, end or delete entries in the Employment History tab to change them.

Contacts saved with organization, department, job title or role values (CSV/Monica import, CardDAV sync, the REST API) update the current entry to match, or create one if none exists. If a **CardDAV** sync (either a device pushing to Meerkat or a pull from a remote address book) or an API update sends values matching the most recently ended entry, for example a phone that hasn't synced yet still holding the old job, they are ignored: an ended job is not brought back and a newer current job is not overwritten. Imports are deliberate writes and always apply, so importing the same organization again reopens it (for example, rehired at the same company). Clearing these values this way (a CardDAV push or import with no organization or job title) does not end or delete the entry: the contact keeps showing the current entry. To clear a job, end or delete the entry in the Employment History tab instead.

Merging contacts moves the source's employment history to the target and recomputes the four fields from the combined history; they are not offered as merge conflicts, because they are derived rather than chosen. If both contacts had a current job, the target ends up with two current entries; both stay listed as current and the earliest-created one fills the four fields. Deleting a contact deletes its employment history.

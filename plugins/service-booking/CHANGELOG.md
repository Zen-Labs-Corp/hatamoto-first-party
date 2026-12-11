# Changelog

## 0.1.0

- First version: installs with its tables, permissions and settings.
- Your `team-member` and `service` pages become the team and the service menu, kept in step when a page is saved, hourly, and when the admin page opens.
- Team hours and time off, rooms, and per-service rules (who does it, rooms, buffer, payment rule, test visit) are set from the admin page.
- A day view with one column per person and room: phone bookings, blocks and time off take the person's (and room's) time and refuse a clash.
- The Appointments admin page with the Day, Team, Rooms, Services and Status tabs.
- The `service_menu`, `team_grid` and `book_button` sections: the menu by category with prices, lengths and Book links, the team grid, and a Book button for a service or a person.
- Price, bookable and who-does-it lines for every service, and `menu` and `team` template functions for the plugin's own sections.
- `Service` and offer structured data on service pages, and a service list and Book action on the home page where the site prints none.
- Online booking on `/appointments`: choose one to four services, a person or Anyone, and a free time. The time is held while the client enters their details, and nobody is booked twice.
- The test visit rule: a service that needs a test first asks for a test time, unless the client has a passing test record that is recent enough.
- Confirmation, reminder, change and cancellation emails, and a notice to the owner for each new, moved or cancelled booking.
- A calendar file for each booking.
- Move or cancel from the link in the email, on `/my-appointment`.
- A service with a payment rule shows "Call to book" until online payment ships.

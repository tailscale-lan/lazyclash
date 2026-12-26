// Build with KF5::KIOCore / Qt5::Widgets or KF6::KIOCore / Qt6::Widgets.
#include <KIO/StoredTransferJob>
#include <QApplication>
#include <QSocketNotifier>
#include <QUrl>
#include <QWidget>
#include <iostream>
#include <string>

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    QWidget window;
    window.show();
    QSocketNotifier input(0, QSocketNotifier::Read);
    QObject::connect(&input, &QSocketNotifier::activated, [&]() {
        std::string uri;
        if (!std::getline(std::cin, uri)) {
            app.quit();
            return;
        }
        const QUrl target(QString::fromStdString(uri));
        auto *job = KIO::storedGet(target, KIO::Reload, KIO::HideProgressInfo);
        QObject::connect(job, &KJob::result, [job, target]() {
            const auto body = job->data();
            // Keep an HTTP error document (which can span many lines) out of
            // the control pipe. Successful bodies are fixture markers or the
            // fresh path returned by the held origin in the Mihomo test.
            const bool matched = body == "direct" || body == "first" || body == "second" || body == target.path().toUtf8();
            std::cout << (!job->error() && matched ? body.toStdString() : "request-failed") << std::endl;
        });
    });
    std::cout << "ready" << std::endl;
    return app.exec();
}

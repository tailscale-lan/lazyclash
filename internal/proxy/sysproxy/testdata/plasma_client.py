"""A single Qt application and network manager for the entire integration test."""
import sys

if sys.argv[1] == "plasma5":
    from PyQt5 import QtCore, QtNetwork, QtWidgets
    read_mode = QtCore.QSocketNotifier.Read
else:
    from PyQt6 import QtCore, QtNetwork, QtWidgets
    read_mode = QtCore.QSocketNotifier.Type.Read

app = QtWidgets.QApplication([])
window = QtWidgets.QWidget()
window.show()
QtNetwork.QNetworkProxyFactory.setUseSystemConfiguration(True)
manager = QtNetwork.QNetworkAccessManager()
reader = QtCore.QSocketNotifier(sys.stdin.fileno(), read_mode)


def request(*args):
    line = sys.stdin.readline()
    if not line:
        app.quit()
        return
    reply = manager.get(QtNetwork.QNetworkRequest(QtCore.QUrl(line.strip())))

    def finished():
        print(bytes(reply.readAll()).decode("ascii") or "request-failed", flush=True)
        reply.deleteLater()
    reply.finished.connect(finished)


reader.activated.connect(request)
print("ready", flush=True)
app.exec()

package org.yatharth.musitify.service;

import lombok.AllArgsConstructor;
import org.springframework.stereotype.Service;
import org.yatharth.musitify.data.entity.*;
import org.yatharth.musitify.data.repository.PlaylistRepository;
import org.yatharth.musitify.data.repository.PlaylistSongRepository;
import org.yatharth.musitify.data.repository.SongRepository;
import org.yatharth.musitify.data.repository.UserSongRepository;
import tools.jackson.core.JacksonException;
import tools.jackson.databind.JsonNode;
import tools.jackson.databind.ObjectMapper;

import java.io.IOException;
import java.util.List;

@Service
@AllArgsConstructor
public class ActionsEngine {

    private ObjectMapper mapper;
    private SongRepository songRepository;
    private PlaylistRepository playlistRepository;
    private PlaylistSongRepository playlistSongRepository;
    private UserSongRepository userSongRepository;

    public void applyActions(List<UserActions> actions, String userId) {
        for (UserActions action : actions) {
            try {
                switch (action.getType()) {
                    case SONG_LIKED -> {
                        JsonNode payload = mapper.readTree(action.getPayload()); // parse the embedded JSON string

                        String url = payload.get("url").asString();
                        String title = payload.get("title").asString();
                        String artist = payload.get("artist").asString();
                        long downloadedAt = payload.get("downloaded_at").asLong();

                        Song song = Song.builder()
                                .id(action.getSongUuid())
                                .url(url)
                                .artist(artist)
                                .title(title)
                                .addedOn(System.currentTimeMillis())
                                .build();

                        User_Song userSong =
                                User_Song.builder().userId(userId).songId(action.getSongUuid()).addedOn(
                                        downloadedAt).build();

                        songRepository.save(song);
                        userSongRepository.save(userSong);
                    }

                    case SONG_UNLIKED -> {
                        Song song = songRepository.findSongById(action.getSongUuid());
                        User_Song userSong = userSongRepository.findUser_SongByUserIdAndSongId(
                                userId
                                , action.getSongUuid()
                        );
                        if (song == null) throw new IOException("Invalid Song");
                        if (userSong == null) throw new IOException("Song not in library");
                        userSongRepository.delete(userSong);
                    }

                    case PLAYLIST_CREATED -> {
                        JsonNode payload = mapper.readTree(action.getPayload());
                        String name = payload.get("name").asString();
                        long createdAt = payload.get("created_at").asLong();

                        Playlist playlist =
                                playlistRepository.findPlaylistByPlaylistNameAndUserId(
                                        name,
                                        userId
                                );
                        if (playlist != null) throw new IOException("Playlist already exists");
                        playlist = Playlist.builder()
                                .userId(userId)
                                .id(action.getPlaylistUuid())
                                .playlistName(name)
                                .createdOn(createdAt)
                                .build();
                        playlistRepository.save(playlist);
                    }

                    case PLAYLIST_DELETED -> {
                        Playlist playlist =
                                playlistRepository.findPlaylistByIdAndUserId(
                                        action.getPlaylistUuid(),
                                        userId
                                );
                        if (playlist == null) throw new IOException("Playlist doesnt exist");
                        playlistRepository.delete(playlist);
                    }

                    case SONG_ADDED_TO_PLAYLIST -> {
                        Playlist_Song exists =
                                playlistSongRepository.getPlaylist_SongBySongIdAndPlaylistId(
                                        action.getSongUuid(),
                                        action.getPlaylistUuid()
                                );
                        if (exists != null) throw new IOException("Song already in playlist");

                        JsonNode payload = mapper.readTree(action.getPayload());
                        int position = payload.get("position").asInt();

                        Playlist_Song playlistSong = Playlist_Song.builder()
                                .playlistId(action.getPlaylistUuid())
                                .songId(action.getSongUuid())
                                .position(position)
                                .addedOn(action.getCreatedAt())
                                .build();

                        playlistSongRepository.save(playlistSong);
                    }

                    case SONG_REMOVED_FROM_PLAYLIST -> {
                        Playlist_Song exists =
                                playlistSongRepository.getPlaylist_SongBySongIdAndPlaylistId(
                                        action.getSongUuid(),
                                        action.getPlaylistUuid()
                                );
                        if (exists == null) throw new IOException("Song not in playlist");
                        playlistSongRepository.delete(exists);
                    }
                }
            } catch (JacksonException | IOException e) {
                System.out.println(e.getMessage());
            }
        }
    }

}
